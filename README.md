# Dogtag

A lightweight, self-hosted homelab inventory and status system that links physical QR code stickers to your machines.

Machine identities are derived automatically from the lowest sorted physical NIC MAC address—meaning your printed QR stickers keep working even if you change a machine's IP address, rename the host, or wipe the disk and install a different OS.

## Features

* **Wipe-Proof Hardware Identity:** Zero manual ID management. Reporters derive a permanent Hardware ID from physical network interfaces (ignoring Docker bridges and virtual adapters).
* **Scan-to-Claim QR Stickers:** Pre-print a batch of generic numbered or named tags (`/t/01`, `/t/02`, `/t/nas`), stick one on a box, scan it with your phone, and tap the machine to bind it.
* **Built-In Label Printing (`/print`):** Generate print-ready sheets directly from the web UI with presets for **Avery L7159**, **L7651**, **L7160**, and **Dymo 99012**, plus a "Skip First N" offset for reusing partial sheets.
* **Live Machine & Container Status:** Displays live hostname, IP addresses, OS, kernel/build, uptime, and running/stopped Docker containers.
* **Multi-Platform Reporters:** Runs as a multi-arch Docker container (Linux `amd64`/`arm64`), a Home Assistant add-on, or a standalone Windows Service (`.exe`).
* **Installable Mobile PWA:** Works as a standalone dark-mode app on Android and iOS when served over HTTPS.

---

## Architecture

| Component | Description |
| :--- | :--- |
| `dogtag-collector` | Single-binary Go web server & UI. Stores machine state in `/data/nodes.json` and tag bindings in `/data/tags.json`. |
| `dogtag-reporter` | Lightweight Alpine container that reports host stats and Docker containers on an interval. |
| `ha-dogtag-reporter` | Home Assistant add-on wrapper around `dogtag-reporter`. |
| `dogtag-reporter-windows` | Standalone Go binary with native Windows Service support (`-install` / `-uninstall`). |

> **Security Note:** Dogtag is designed for private LAN and Tailnet environments behind a reverse proxy. Reporter check-ins are authenticated via `DOGTAG_API_TOKEN`, while the web UI is intentionally frictionless for fast mobile scanning.

---

## 1. Deploy Dogtag Collector

Create a `docker-compose.yaml` on your host:

```yaml
services:
  dogtag-collector:
    image: ghcr.io/walkerleigh/dogtag-collector:latest
    container_name: dogtag-collector
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      - DOGTAG_API_TOKEN=change-this-to-a-long-random-token
      - PUBLIC_URL=[https://dogtag.yourdomain.com](https://dogtag.yourdomain.com)
      - STALE_MINUTES=15
      - TZ=Australia/Sydney
    volumes:
      - ./data:/data
```

Start the collector:

```bash
docker compose up -d
```

* Set `PUBLIC_URL` to your reverse-proxy HTTPS domain so every generated QR code encodes your permanent URL (even if you open the UI via a local IP).

---

## 2. Deploy Reporters

### Linux / Docker

Create a `.env` file:

```env
DOGTAG_API_TOKEN=change-this-to-a-long-random-token
DOGTAG_ROLE=NAS / Media Server
DOGTAG_COLLECTOR_URL=[https://dogtag.yourdomain.com/api/report](https://dogtag.yourdomain.com/api/report)
INTERVAL=300
```

Create a `docker-compose.yaml`:

```yaml
services:
  dogtag-reporter:
    image: ghcr.io/walkerleigh/dogtag-reporter:latest
    container_name: dogtag-reporter
    network_mode: host
    restart: unless-stopped
    environment:
      - DOGTAG_API_TOKEN=${DOGTAG_API_TOKEN}
      - ROLE=${DOGTAG_ROLE}
      - COLLECTOR_URL=${DOGTAG_COLLECTOR_URL}
      - INTERVAL=${INTERVAL:-300}
      - TZ=Australia/Sydney
    volumes:
      - /etc/os-release:/host/os-release:ro
      - /var/run/docker.sock:/var/run/docker.sock:ro
```

*(Both volume mounts are optional. Omit them if you don't want to report host OS or Docker containers.)*

### Home Assistant Add-on

1. In Home Assistant, go to **Settings → Add-ons → Add-on Store**.
2. Click the **⋮** menu in the top-right corner and select **Repositories**.
3. Add `https://github.com/walkerleigh/dogtag` and click **Add**.
4. Refresh the page, install **Dogtag Reporter**, configure your `collector_url` and `dogtag_api_token`, and start the add-on.
5. *(Optional)* Disable **Protection mode** on the add-on Info tab if you want it to list your Home Assistant containers.

### Windows (Native Service)

1. Download `dogtag-reporter.exe` from the latest **Build Windows Reporter** run in the GitHub **Actions** tab.
2. Place `dogtag-reporter.exe` and a `.env` file (based on `dogtag-reporter-windows/.env.example`) in a permanent folder such as `C:\Program Files\Dogtag\`.
3. Test it once in PowerShell by running `.\dogtag-reporter.exe` and confirming it logs `Reported OK`, then press `Ctrl+C`.
4. Install and start the Windows Service from an **Administrator** PowerShell window:

```powershell
.\dogtag-reporter.exe -install
```

To stop and remove the service later:

```powershell
.\dogtag-reporter.exe -uninstall
```

---

## 3. Printing QR Labels

1. Open `/tags` in the Dogtag web UI and click **Print Labels** (`/print`).
2. Choose a label template (**Avery L7159**, **L7651**, **L7160**, or **Dymo 99012**).
3. Select **Existing Tags**, generate a **Numbered Range** (e.g., `01` to `24`), or enter a **Custom List**.
4. Use **Skip First N** if you are reusing a partially printed sheet.
5. In your browser's Print dialog, set **Scale = 100%**, **Margins = None**, and disable **Headers and footers**.
   * *Tip:* For inkjet printers using A4 label sheets, use the rear/manual feed tray and set Media Type to **Labels** or **Heavyweight Paper** to prevent feed slippage.

---

## 4. Installing as a Mobile PWA

When served over HTTPS via your reverse proxy:

* **Android (Chrome):** Open your Dogtag URL, tap **⋮ → Add to Home screen → Install**. Scanning any Dogtag QR sticker will then open directly inside the installed app.
* **iOS (Safari):** Open your Dogtag URL, tap **Share → Add to Home Screen** (with **Open as Web App** enabled).

---

## Environment Variables

### Collector (`dogtag-collector`)

| Variable | Default | Description |
| :--- | :--- | :--- |
| `DOGTAG_API_TOKEN` | *(none)* | Bearer token required for `POST /api/report` (falls back to `API_TOKEN`). |
| `PUBLIC_URL` | *(auto)* | Base URL encoded into QR codes (e.g., `https://dogtag.yourdomain.com`). |
| `PORT` | `8080` | Internal HTTP listen port. |
| `STALE_MINUTES` | `15` | Minutes before a machine is marked `STALE`. |
| `DATA_FILE` | `/data/nodes.json` | Path to machine state file. |
| `TAGS_FILE` | `/data/tags.json` | Path to tag-to-hardware-ID mapping file. |

### Reporter (`dogtag-reporter` & Windows)

| Variable | Default | Description |
| :--- | :--- | :--- |
| `COLLECTOR_URL` | *(required)* | Full URL to the collector's `/api/report` endpoint. |
| `DOGTAG_API_TOKEN` | *(required)* | Must match the collector's token. |
| `ROLE` | `Unspecified` | Human-readable description of the machine's role. |
| `INTERVAL` | `300` | Check-in interval in seconds. |
| `NODE_ID` | *(auto MAC)* | Optional manual override for the Hardware ID. |

---

## License

See [LICENSE](LICENSE) for details.