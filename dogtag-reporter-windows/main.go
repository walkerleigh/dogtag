package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "DogtagReporter"

type Payload struct {
	ID         string `json:"id"`
	Hostname   string `json:"hostname"`
	Role       string `json:"role"`
	IPs        string `json:"ips"`
	OS         string `json:"os"`
	Uptime     string `json:"uptime"`
	Kernel     string `json:"kernel"`
	Containers []any  `json:"containers"`
}

func loadEnvFile() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	envPath := filepath.Join(filepath.Dir(exe), ".env")
	f, err := os.Open(envPath)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}

func isVirtualAdapter(name string) bool {
	lower := strings.ToLower(name)
	for _, skip := range []string{
		"loopback", "vethernet", "wsl", "docker", "vmware",
		"virtualbox", "hyper-v", "bluetooth", "npcap", "zerotier",
		"tailscale", "wireguard", "tap-", "tun", "teredo", "isatap",
	} {
		if strings.Contains(lower, skip) {
			return true
		}
	}
	return false
}

func getHardwareID(fallbackHost string) string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return strings.ToLower(fallbackHost)
	}
	var macs []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || len(iface.HardwareAddr) == 0 {
			continue
		}
		if isVirtualAdapter(iface.Name) {
			continue
		}
		mac := strings.ToLower(strings.ReplaceAll(iface.HardwareAddr.String(), ":", ""))
		if mac != "" && mac != "000000000000" {
			macs = append(macs, mac)
		}
	}
	if len(macs) == 0 {
		return strings.ToLower(fallbackHost)
	}
	sort.Strings(macs)
	return macs[0]
}

func getIPs() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		lower := strings.ToLower(iface.Name)
		if strings.Contains(lower, "vethernet") || strings.Contains(lower, "wsl") || strings.Contains(lower, "docker") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			ips = append(ips, ip.String())
		}
	}
	return strings.Join(ips, ", ")
}

func getUptime() string {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	getTickCount64 := kernel32.NewProc("GetTickCount64")
	r1, _, _ := getTickCount64.Call()
	d := time.Duration(uint64(r1)) * time.Millisecond

	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	return fmt.Sprintf("up %d days, %d hours, %d minutes", days, hours, mins)
}

func getOSInfo() (string, string) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return "Windows", ""
	}
	defer k.Close()

	product, _, _ := k.GetStringValue("ProductName")
	displayVer, _, _ := k.GetStringValue("DisplayVersion")
	buildStr, _, _ := k.GetStringValue("CurrentBuildNumber")
	ubr, _, ubrErr := k.GetIntegerValue("UBR")

	// Windows 11 still reports "Windows 10" in ProductName; correct for build >= 22000
	if buildNum, err := strconv.Atoi(buildStr); err == nil && buildNum >= 22000 {
		product = strings.Replace(product, "Windows 10", "Windows 11", 1)
	}
	if displayVer != "" {
		product = fmt.Sprintf("%s (%s)", product, displayVer)
	}

	kernel := ""
	if buildStr != "" {
		if ubrErr == nil {
			kernel = fmt.Sprintf("Build %s.%d", buildStr, ubr)
		} else {
			kernel = "Build " + buildStr
		}
	}
	return product, kernel
}

func sendReport(client *http.Client, collectorURL, token, nodeID, role string) error {
	host, _ := os.Hostname()
	osName, kernel := getOSInfo()

	payload := Payload{
		ID:         nodeID,
		Hostname:   host,
		Role:       role,
		IPs:        getIPs(),
		OS:         osName,
		Uptime:     getUptime(),
		Kernel:     kernel,
		Containers: []any{},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, collectorURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("collector returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func runLoop(stopCh <-chan struct{}) {
	loadEnvFile()

	collectorURL := os.Getenv("COLLECTOR_URL")
	token := os.Getenv("DOGTAG_API_TOKEN")
	if token == "" {
		token = os.Getenv("API_TOKEN")
	}
	role := os.Getenv("ROLE")
	if role == "" {
		role = "Windows Machine"
	}
	intervalSec, err := strconv.Atoi(os.Getenv("INTERVAL"))
	if err != nil || intervalSec < 10 {
		intervalSec = 300
	}

	host, _ := os.Hostname()
	nodeID := os.Getenv("NODE_ID")
	if nodeID == "" {
		nodeID = getHardwareID(host)
	}

	if collectorURL == "" || token == "" {
		log.Println("ERROR: COLLECTOR_URL and DOGTAG_API_TOKEN must be set in .env or environment")
		return
	}

	log.Printf("Starting dogtag-reporter for '%s' (every %ds) -> %s", nodeID, intervalSec, collectorURL)
	client := &http.Client{Timeout: 10 * time.Second}

	reportOnce := func() {
		if err := sendReport(client, collectorURL, token, nodeID, role); err != nil {
			log.Printf("Report failed: %v", err)
		} else {
			log.Printf("Reported OK (%s)", host)
		}
	}

	reportOnce()
	ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			reportOnce()
		case <-stopCh:
			return
		}
	}
}

type dogtagService struct{}

func (m *dogtagService) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	stopCh := make(chan struct{})
	go runLoop(stopCh)

	changes <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}
	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			close(stopCh)
			return false, 0
		}
	}
	return false, 0
}

func installService() error {
	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	if s, err := m.OpenService(serviceName); err == nil {
		s.Close()
		return fmt.Errorf("service %s is already installed", serviceName)
	}

	s, err := m.CreateService(serviceName, exePath, mgr.Config{
		DisplayName: "Dogtag Reporter",
		Description: "Reports machine status to Dogtag Collector",
		StartType:   mgr.StartAutomatic,
	})
	if err != nil {
		return err
	}
	defer s.Close()

	return s.Start()
}

func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("service %s is not installed", serviceName)
	}
	defer s.Close()

	_, _ = s.Control(svc.Stop)
	time.Sleep(1 * time.Second)
	return s.Delete()
}

func main() {
	install := flag.Bool("install", false, "Install and start as a Windows Service (requires Admin)")
	uninstall := flag.Bool("uninstall", false, "Stop and remove the Windows Service (requires Admin)")
	flag.Parse()

	if *install {
		if err := installService(); err != nil {
			log.Fatalf("Install failed: %v", err)
		}
		fmt.Println("DogtagReporter service installed and started.")
		return
	}
	if *uninstall {
		if err := uninstallService(); err != nil {
			log.Fatalf("Uninstall failed: %v", err)
		}
		fmt.Println("DogtagReporter service removed.")
		return
	}

	isService, err := svc.IsWindowsService()
	if err == nil && isService {
		_ = svc.Run(serviceName, &dogtagService{})
		return
	}

	// Interactive foreground mode for testing
	runLoop(make(chan struct{}))
}
