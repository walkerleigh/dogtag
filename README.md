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