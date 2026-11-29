package main

import (
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Node struct {
	ID       string    `json:"id"`
	Role     string    `json:"role"`
	IPs      string    `json:"ips"`
	Uptime   string    `json:"uptime"`
	Kernel   string    `json:"kernel"`
	LastSeen time.Time `json:"last_seen"`
}

type Store struct {
	mu       sync.RWMutex
	nodes    map[string]Node
	filePath string
}

func NewStore(path string) *Store {
	s := &Store{
		nodes:    make(map[string]Node),
		filePath: path,
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &s.nodes)
	}
	return s
}

func (s *Store) Upsert(n Node) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n.LastSeen = time.Now().UTC()
	s.nodes[n.ID] = n
	return s.saveLocked()
}

func (s *Store) Get(id string) (Node, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, ok := s.nodes[id]
	return n, ok
}

func (s *Store) All() []Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]Node, 0, len(s.nodes))
	for _, n := range s.nodes {
		list = append(list, n)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list
}

func (s *Store) saveLocked() error {
	_ = os.MkdirAll(filepath.Dir(s.filePath), 0755)
	data, err := json.MarshalIndent(s.nodes, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.filePath, data, 0644)
}

const nodePageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Node.ID}} — Machine Status</title>
<style>
  :root { color-scheme: dark; }
  body { font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
  .card { max-width: 480px; margin: 0 auto; background: #1e293b; border-radius: 14px; padding: 20px; box-shadow: 0 10px 25px rgba(0,0,0,0.4); }
  .header { display: flex; justify-content: space-between; align-items: center; border-bottom: 1px solid #334155; padding-bottom: 14px; margin-bottom: 16px; }
  h1 { margin: 0; font-size: 1.5rem; letter-spacing: -0.02em; }
  .badge { padding: 4px 10px; border-radius: 999px; font-size: 0.8rem; font-weight: 600; }
  .online { background: #064e3b; color: #34d399; }
  .stale { background: #7f1d1d; color: #f87171; }
  .row { margin-bottom: 14px; }
  .label { font-size: 0.75rem; text-transform: uppercase; color: #94a3b8; letter-spacing: 0.05em; margin-bottom: 4px; }
  .val { font-size: 1.05rem; font-family: ui-monospace, SFMono-Regular, monospace; word-break: break-all; background: #0f172a; padding: 10px 12px; border-radius: 8px; }
  .role { font-family: system-ui, sans-serif; background: transparent; padding: 0; color: #e2e8f0; }
  .footer { margin-top: 18px; font-size: 0.8rem; color: #64748b; display: flex; justify-content: space-between; }
  a { color: #38bdf8; text-decoration: none; }
</style>
</head>
<body>
  <div class="card">
    <div class="header">
      <h1>{{.Node.ID}}</h1>
      {{if .IsStale}}<span class="badge stale">STALE</span>{{else}}<span class="badge online">ONLINE</span>{{end}}
    </div>
    <div class="row">
      <div class="label">Role</div>
      <div class="val role">{{.Node.Role}}</div>
    </div>
    <div class="row">
      <div class="label">IP Addresses</div>
      <div class="val">{{.Node.IPs}}</div>
    </div>
    <div class="row">
      <div class="label">Uptime</div>
      <div class="val">{{.Node.Uptime}}</div>
    </div>
    <div class="row">
      <div class="label">Kernel</div>
      <div class="val">{{.Node.Kernel}}</div>
    </div>
    <div class="footer">
      <span>Seen {{.Ago}} ago</span>
      <a href="/">All Machines</a>
    </div>
  </div>
</body>
</html>`

const indexPageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>My Machines</title>
<style>
  :root { color-scheme: dark; }
  body { font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
  .wrap { max-width: 560px; margin: 0 auto; }
  h1 { font-size: 1.4rem; margin-bottom: 16px; }
  a.item { display: flex; justify-content: space-between; align-items: center; background: #1e293b; padding: 14px 16px; border-radius: 10px; margin-bottom: 10px; text-decoration: none; color: inherit; }
  .meta { font-size: 0.85rem; color: #94a3b8; margin-top: 2px; }
  .dot { width: 10px; height: 10px; border-radius: 50%; }
  .ok { background: #34d399; }
  .bad { background: #f87171; }
</style>
</head>
<body>
  <div class="wrap">
    <h1>My Machines</h1>
    {{range .}}
    <a class="item" href="/n/{{.Node.ID}}">
      <div>
        <strong>{{.Node.ID}}</strong>
        <div class="meta">{{.Node.IPs}} &middot; {{.Ago}} ago</div>
      </div>
      <span class="dot {{if .IsStale}}bad{{else}}ok{{end}}"></span>
    </a>
    {{else}}
    <p style="color:#94a3b8;">No machines have reported yet.</p>
    {{end}}
  </div>
</body>
</html>`

func main() {
	port := envOr("PORT", "8080")
	token := os.Getenv("DOGTAG_API_TOKEN")
	dataFile := envOr("DATA_FILE", "/data/nodes.json")
	staleMins, _ := strconv.Atoi(envOr("STALE_MINUTES", "15"))
	staleThreshold := time.Duration(staleMins) * time.Minute

	store := NewStore(dataFile)
	nodeTmpl := template.Must(template.New("node").Parse(nodePageHTML))
	indexTmpl := template.Must(template.New("index").Parse(indexPageHTML))

	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/report", func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if auth != token {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		var n Node
		if err := json.NewDecoder(r.Body).Decode(&n); err != nil || n.ID == "" {
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		if err := store.Upsert(n); err != nil {
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /n/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		n, ok := store.Get(id)
		if !ok {
			http.Error(w, "node not found", http.StatusNotFound)
			return
		}
		ago := time.Since(n.LastSeen).Round(time.Second)
		data := struct {
			Node    Node
			IsStale bool
			Ago     string
		}{n, ago > staleThreshold, ago.String()}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = nodeTmpl.Execute(w, data)
	})

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		type view struct {
			Node    Node
			IsStale bool
			Ago     string
		}
		all := store.All()
		items := make([]view, 0, len(all))
		for _, n := range all {
			ago := time.Since(n.LastSeen).Round(time.Second)
			items = append(items, view{n, ago > staleThreshold, ago.String()})
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = indexTmpl.Execute(w, items)
	})

	log.Printf("Listening on :%s (data: %s)", port, dataFile)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
