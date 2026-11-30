package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"image"
	"image/color"
	"image/png"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

type Container struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Status string `json:"status"`
}

type Node struct {
	ID         string      `json:"id"`
	Hostname   string      `json:"hostname"`
	Role       string      `json:"role"`
	IPs        string      `json:"ips"`
	OS         string      `json:"os"`
	Uptime     string      `json:"uptime"`
	Kernel     string      `json:"kernel"`
	Containers []Container `json:"containers"`
	LastSeen   time.Time   `json:"last_seen"`
}

func (n Node) DisplayName() string {
	if n.Hostname != "" {
		return n.Hostname
	}
	return n.ID
}

func (n Node) IPList() []string {
	var list []string
	for _, part := range strings.Split(n.IPs, ",") {
		if ip := strings.TrimSpace(part); ip != "" {
			list = append(list, ip)
		}
	}
	return list
}

type TagEntry struct {
	Tag      string
	NodeID   string
	NodeName string
}

type LabelTemplate struct {
	ID         string
	Name       string
	PageSize   string  // CSS @page size
	PageW      float64 // mm
	PageH      float64 // mm
	Cols       int
	Rows       int
	LabelW     float64 // mm
	LabelH     float64 // mm
	MarginTop  float64 // mm
	MarginLeft float64 // mm
	GapX       float64 // mm
	GapY       float64 // mm
	QRSize     float64 // mm
	FontSize   string
}

var labelTemplates = []LabelTemplate{
	{
		ID: "l7159", Name: "Avery L7159 (A4 — 24 labels, 63.5×33.9mm)",
		PageSize: "A4 portrait", PageW: 210, PageH: 297,
		Cols: 3, Rows: 8, LabelW: 63.5, LabelH: 33.9,
		MarginTop: 12.9, MarginLeft: 7.25, GapX: 2.5, GapY: 0,
		QRSize: 26, FontSize: "13pt",
	},
	{
		ID: "l7651", Name: "Avery L7651 (A4 — 65 labels, 38.1×21.2mm)",
		PageSize: "A4 portrait", PageW: 210, PageH: 297,
		Cols: 5, Rows: 13, LabelW: 38.1, LabelH: 21.2,
		MarginTop: 10.7, MarginLeft: 4.75, GapX: 2.5, GapY: 0,
		QRSize: 16.5, FontSize: "9pt",
	},
	{
		ID: "l7160", Name: "Avery L7160 (A4 — 21 labels, 63.5×38.1mm)",
		PageSize: "A4 portrait", PageW: 210, PageH: 297,
		Cols: 3, Rows: 7, LabelW: 63.5, LabelH: 38.1,
		MarginTop: 15.15, MarginLeft: 7.25, GapX: 2.5, GapY: 0,
		QRSize: 29, FontSize: "14pt",
	},
	{
		ID: "dymo99012", Name: "Dymo 99012 (Roll — 89×36mm)",
		PageSize: "89mm 36mm", PageW: 89, PageH: 36,
		Cols: 1, Rows: 1, LabelW: 89, LabelH: 36,
		MarginTop: 0, MarginLeft: 0, GapX: 0, GapY: 0,
		QRSize: 28, FontSize: "15pt",
	},
}

func findTemplate(id string) LabelTemplate {
	for _, t := range labelTemplates {
		if t.ID == id {
			return t
		}
	}
	return labelTemplates[0]
}

type Store struct {
	mu        sync.RWMutex
	nodes     map[string]Node
	tags      map[string]string // tag -> nodeID
	nodesFile string
	tagsFile  string
}

func NewStore(nodesPath, tagsPath string) *Store {
	s := &Store{
		nodes:     make(map[string]Node),
		tags:      make(map[string]string),
		nodesFile: nodesPath,
		tagsFile:  tagsPath,
	}
	if data, err := os.ReadFile(nodesPath); err == nil {
		_ = json.Unmarshal(data, &s.nodes)
	}
	if data, err := os.ReadFile(tagsPath); err == nil {
		_ = json.Unmarshal(data, &s.tags)
	}
	return s
}

func (s *Store) Upsert(n Node) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n.LastSeen = time.Now().UTC()
	s.nodes[n.ID] = n
	return saveJSON(s.nodesFile, s.nodes)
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
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].DisplayName()) < strings.ToLower(list[j].DisplayName())
	})
	return list
}

func (s *Store) GetTag(tag string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.tags[tag]
	return id, ok
}

func (s *Store) TagForNode(nodeID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for tag, id := range s.tags {
		if id == nodeID {
			return tag
		}
	}
	return ""
}

func (s *Store) AllTags() []TagEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]TagEntry, 0, len(s.tags))
	for tag, nodeID := range s.tags {
		name := nodeID
		if n, ok := s.nodes[nodeID]; ok {
			name = n.DisplayName()
		}
		list = append(list, TagEntry{Tag: tag, NodeID: nodeID, NodeName: name})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Tag < list[j].Tag })
	return list
}

func (s *Store) BindTag(tag, nodeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tags[tag] = nodeID
	return saveJSON(s.tagsFile, s.tags)
}

func (s *Store) UnbindTag(tag string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tags, tag)
	return saveJSON(s.tagsFile, s.tags)
}

func saveJSON(path string, v any) error {
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func baseURL(r *http.Request, configured string) string {
	if configured != "" {
		return strings.TrimRight(configured, "/")
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

const nodePageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Node.DisplayName}} — Dogtag</title>
<style>
  :root { color-scheme: dark; }
  body { font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
  .card { max-width: 480px; margin: 0 auto; background: #1e293b; border-radius: 14px; padding: 20px; box-shadow: 0 10px 25px rgba(0,0,0,0.4); }
  .header { display: flex; justify-content: space-between; align-items: center; gap: 10px; border-bottom: 1px solid #334155; padding-bottom: 14px; margin-bottom: 16px; }
  h1 { margin: 0; font-size: 1.5rem; letter-spacing: -0.02em; }
  .badges { display: flex; gap: 6px; align-items: center; }
  .badge { padding: 4px 10px; border-radius: 999px; font-size: 0.78rem; font-weight: 600; }
  .tag { background: #1e3a8a; color: #93c5fd; }
  .online { background: #064e3b; color: #34d399; }
  .stale { background: #7f1d1d; color: #f87171; }
  .row { margin-bottom: 14px; }
  .label { font-size: 0.75rem; text-transform: uppercase; color: #94a3b8; letter-spacing: 0.05em; margin-bottom: 4px; }
  .val { font-size: 1.02rem; font-family: ui-monospace, SFMono-Regular, monospace; word-break: break-all; background: #0f172a; padding: 10px 12px; border-radius: 8px; }
  .ip-line + .ip-line { margin-top: 4px; }
  .role { font-family: system-ui, sans-serif; background: transparent; padding: 0; color: #e2e8f0; }
  .c-list { background: #0f172a; border-radius: 8px; padding: 6px 12px; }
  .c-item { display: flex; justify-content: space-between; align-items: center; gap: 10px; padding: 7px 0; border-bottom: 1px solid #1e293b; }
  .c-item:last-child { border-bottom: none; }
  .c-name { font-family: ui-monospace, SFMono-Regular, monospace; font-size: 0.92rem; word-break: break-all; }
  .c-status { font-size: 0.78rem; color: #94a3b8; margin-top: 2px; }
  .dot { width: 9px; height: 9px; border-radius: 50%; flex-shrink: 0; }
  .ok { background: #34d399; }
  .bad { background: #f87171; }
  .qr-box { margin-top: 18px; padding-top: 16px; border-top: 1px solid #334155; text-align: center; }
  .qr-img { background: #ffffff; padding: 10px; border-radius: 10px; width: 160px; height: 160px; }
  .qr-url { font-size: 0.78rem; color: #94a3b8; font-family: ui-monospace, SFMono-Regular, monospace; margin: 8px 0 6px; word-break: break-all; }
  .footer { margin-top: 18px; font-size: 0.85rem; color: #64748b; display: flex; justify-content: space-between; align-items: center; }
  .nav-links { display: flex; gap: 14px; }
  a { color: #38bdf8; text-decoration: none; }
  .unlink-form { margin-top: 14px; padding-top: 14px; border-top: 1px solid #334155; text-align: right; }
  .btn-unlink { background: transparent; border: 1px solid #475569; color: #94a3b8; padding: 6px 12px; border-radius: 8px; font-size: 0.8rem; cursor: pointer; }
  .btn-unlink:hover { border-color: #f87171; color: #f87171; }
</style>
</head>
<body>
  <div class="card">
    <div class="header">
      <h1>{{.Node.DisplayName}}</h1>
      <div class="badges">
        {{if .Tag}}<span class="badge tag">#{{.Tag}}</span>{{end}}
        {{if .IsStale}}<span class="badge stale">STALE</span>{{else}}<span class="badge online">ONLINE</span>{{end}}
      </div>
    </div>
    <div class="row">
      <div class="label">Role</div>
      <div class="val role">{{.Node.Role}}</div>
    </div>
    <div class="row">
      <div class="label">IP Addresses</div>
      <div class="val">
        {{range .Node.IPList}}<div class="ip-line">{{.}}</div>{{else}}—{{end}}
      </div>
    </div>
    {{if .Node.OS}}
    <div class="row">
      <div class="label">OS</div>
      <div class="val">{{.Node.OS}}</div>
    </div>
    {{end}}
    <div class="row">
      <div class="label">Kernel</div>
      <div class="val">{{.Node.Kernel}}</div>
    </div>
    <div class="row">
      <div class="label">Uptime</div>
      <div class="val">{{.Node.Uptime}}</div>
    </div>
    {{if .Node.Containers}}
    <div class="row">
      <div class="label">Containers ({{len .Node.Containers}})</div>
      <div class="c-list">
        {{range .Node.Containers}}
        <div class="c-item">
          <div>
            <div class="c-name">{{.Name}}</div>
            <div class="c-status">{{.Status}}</div>
          </div>
          <span class="dot {{if eq .State "running"}}ok{{else}}bad{{end}}" title="{{.State}}"></span>
        </div>
        {{end}}
      </div>
    </div>
    {{end}}
    <div class="row">
      <div class="label">Hardware ID</div>
      <div class="val">{{.Node.ID}}</div>
    </div>
    {{if .Tag}}
    <div class="qr-box">
      <img class="qr-img" src="/qr/{{.Tag}}.png" alt="QR Code for Tag #{{.Tag}}">
      <div class="qr-url">{{.TagURL}}</div>
      <a href="/qr/{{.Tag}}.png" download="dogtag-{{.Tag}}.png" style="font-size:0.82rem;">Download QR PNG</a>
    </div>
    {{end}}
    <div class="footer">
      <span>Seen {{.Ago}} ago</span>
      <div class="nav-links">
        <a href="/tags">Tags</a>
        <a href="/">All Machines</a>
      </div>
    </div>
    {{if .Tag}}
    <form class="unlink-form" method="POST" action="/t/{{.Tag}}/unbind" onsubmit="return confirm('Unlink tag #{{.Tag}} from {{.Node.DisplayName}}?');">
      <button type="submit" class="btn-unlink">Unlink Tag #{{.Tag}}</button>
    </form>
    {{end}}
  </div>
</body>
</html>`

const claimPageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Link Tag #{{.Tag}} — Dogtag</title>
<style>
  :root { color-scheme: dark; }
  body { font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
  .wrap { max-width: 520px; margin: 0 auto; }
  h1 { font-size: 1.4rem; margin-bottom: 6px; }
  p.sub { color: #94a3b8; margin-top: 0; margin-bottom: 18px; font-size: 0.92rem; }
  .qr-box { background: #1e293b; border-radius: 12px; padding: 16px; text-align: center; margin-bottom: 20px; }
  .qr-img { background: #ffffff; padding: 10px; border-radius: 10px; width: 150px; height: 150px; }
  .qr-url { font-size: 0.78rem; color: #94a3b8; font-family: ui-monospace, SFMono-Regular, monospace; margin: 8px 0 6px; word-break: break-all; }
  form.pick { margin-bottom: 10px; }
  button.item { width: 100%; text-align: left; display: flex; justify-content: space-between; align-items: center; background: #1e293b; border: 1px solid #334155; color: inherit; padding: 14px 16px; border-radius: 10px; cursor: pointer; font: inherit; }
  button.item:hover { border-color: #38bdf8; background: #26354d; }
  .meta { font-size: 0.85rem; color: #94a3b8; margin-top: 2px; }
  .tag-pill { font-size: 0.75rem; background: #334155; color: #cbd5e1; padding: 3px 8px; border-radius: 999px; }
  .footer { margin-top: 18px; font-size: 0.85rem; display: flex; gap: 16px; }
  a { color: #38bdf8; text-decoration: none; }
</style>
</head>
<body>
  <div class="wrap">
    <h1>Link Tag #{{.Tag}}</h1>
    <div class="qr-box">
      <img class="qr-img" src="/qr/{{.Tag}}.png" alt="QR Code for Tag #{{.Tag}}">
      <div class="qr-url">{{.TagURL}}</div>
      <a href="/qr/{{.Tag}}.png" download="dogtag-{{.Tag}}.png" style="font-size:0.82rem;">Download QR PNG</a>
    </div>
    <p class="sub">Tap the machine this sticker is attached to:</p>
    {{range .Items}}
    <form class="pick" method="POST" action="/t/{{$.Tag}}/bind">
      <input type="hidden" name="node_id" value="{{.Node.ID}}">
      <button type="submit" class="item">
        <div>
          <strong>{{.Node.DisplayName}}</strong>
          <div class="meta">{{.Node.IPs}} &middot; {{.Node.ID}}</div>
        </div>
        {{if .ExistingTag}}<span class="tag-pill">Tag #{{.ExistingTag}}</span>{{else}}<span class="tag-pill" style="background:#064e3b;color:#34d399;">Unassigned</span>{{end}}
      </button>
    </form>
    {{else}}
    <p style="color:#94a3b8;">No machines have reported yet. Deploy dogtag-reporter on a machine, then refresh this page.</p>
    {{end}}
    <div class="footer">
      <a href="/tags">All Tags</a>
      <a href="/">All Machines</a>
    </div>
  </div>
</body>
</html>`

const tagsPageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Tags — Dogtag</title>
<style>
  :root { color-scheme: dark; }
  body { font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
  .wrap { max-width: 640px; margin: 0 auto; }
  .top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; gap: 10px; }
  .top-links { display: flex; gap: 10px; align-items: center; }
  h1 { font-size: 1.4rem; margin: 0; }
  a { color: #38bdf8; text-decoration: none; }
  a.nav-btn { background: #1e293b; border: 1px solid #334155; color: #38bdf8; padding: 6px 12px; border-radius: 8px; font-size: 0.88rem; }
  a.nav-btn:hover { border-color: #38bdf8; }
  .open-form { display: flex; gap: 8px; margin-bottom: 22px; }
  .open-form input { flex: 1; background: #1e293b; border: 1px solid #334155; color: #f8fafc; padding: 10px 14px; border-radius: 10px; font-size: 1rem; }
  .open-form button { background: #2563eb; border: none; color: #ffffff; padding: 10px 18px; border-radius: 10px; font-size: 0.95rem; font-weight: 600; cursor: pointer; }
  .open-form button:hover { background: #1d4ed8; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 14px; }
  .tile { background: #1e293b; border-radius: 12px; padding: 14px; text-align: center; }
  .tile img { background: #ffffff; padding: 8px; border-radius: 8px; width: 128px; height: 128px; }
  .tile-title { font-weight: 700; margin-top: 8px; font-size: 1rem; }
  .tile-sub { font-size: 0.82rem; color: #94a3b8; margin-top: 2px; word-break: break-all; }
  .tile-links { margin-top: 8px; font-size: 0.8rem; display: flex; justify-content: center; gap: 12px; }
</style>
</head>
<body>
  <div class="wrap">
    <div class="top">
      <h1>Tags</h1>
      <div class="top-links">
        <a class="nav-btn" href="/print">Print Labels</a>
        <a href="/">All Machines</a>
      </div>
    </div>
    <form class="open-form" method="GET" action="/tags/open">
      <input type="text" name="tag" placeholder="Open or create tag (e.g. 01, 02, nas)" required>
      <button type="submit">Open</button>
    </form>
    <div class="grid">
      {{range .}}
      <div class="tile">
        <a href="/t/{{.Tag}}"><img src="/qr/{{.Tag}}.png" alt="QR #{{.Tag}}"></a>
        <div class="tile-title">#{{.Tag}}</div>
        <div class="tile-sub">{{.NodeName}}</div>
        <div class="tile-links">
          <a href="/t/{{.Tag}}">View</a>
          <a href="/qr/{{.Tag}}.png" download="dogtag-{{.Tag}}.png">PNG</a>
        </div>
      </div>
      {{else}}
      <p style="color:#94a3b8; grid-column: 1 / -1;">No tags linked yet. Enter a tag number above to preview its QR code and link it to a machine.</p>
      {{end}}
    </div>
  </div>
</body>
</html>`

const printPageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Print Labels — Dogtag</title>
<style>
  * { box-sizing: border-box; }
  body { font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
  .controls { max-width: 760px; margin: 0 auto 24px; background: #1e293b; border-radius: 14px; padding: 20px; }
  .top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; }
  .top h1 { margin: 0; font-size: 1.35rem; }
  .top a { color: #38bdf8; text-decoration: none; font-size: 0.9rem; margin-left: 14px; }
  .form-row { display: flex; flex-wrap: wrap; gap: 12px; margin-bottom: 14px; align-items: flex-end; }
  .field { display: flex; flex-direction: column; gap: 4px; }
  .field label { font-size: 0.78rem; color: #94a3b8; text-transform: uppercase; letter-spacing: 0.04em; }
  .field input, .field select { background: #0f172a; border: 1px solid #334155; color: #f8fafc; padding: 8px 10px; border-radius: 8px; font-size: 0.92rem; }
  .checks { display: flex; flex-wrap: wrap; gap: 8px; background: #0f172a; padding: 10px; border-radius: 8px; }
  .check-pill { display: inline-flex; align-items: center; gap: 6px; background: #1e293b; padding: 5px 10px; border-radius: 999px; font-size: 0.85rem; cursor: pointer; }
  .actions { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; margin-top: 14px; }
  .btn { background: #2563eb; border: none; color: #fff; padding: 9px 16px; border-radius: 8px; font-weight: 600; cursor: pointer; font-size: 0.92rem; }
  .btn:hover { background: #1d4ed8; }
  .btn-print { background: #059669; }
  .btn-print:hover { background: #047857; }
  .tip { font-size: 0.8rem; color: #94a3b8; }
  .preview-wrap { display: flex; flex-direction: column; align-items: center; gap: 20px; }
  .sheet { background: #ffffff; color: #000000; box-shadow: 0 10px 30px rgba(0,0,0,0.5); overflow: hidden; }
  .label { display: flex; align-items: center; gap: 2.5mm; padding: 1.5mm 2.5mm; overflow: hidden; border: 0.2mm dashed #cbd5e1; }
  .label.blank { border-color: #f1f5f9; }
  .label img { display: block; flex-shrink: 0; }
  .label-text { min-width: 0; line-height: 1.15; }
  .label-tag { font-weight: 800; word-break: break-all; }
  .label-sub { font-size: 6.5pt; color: #475569; font-family: ui-monospace, SFMono-Regular, monospace; margin-top: 1mm; }
  {{.DynamicCSS}}
  @media print {
    body { background: #ffffff; padding: 0; margin: 0; }
    .no-print { display: none !important; }
    .preview-wrap { display: block; }
    .sheet { box-shadow: none; margin: 0; break-after: page; page-break-after: always; }
    .sheet:last-child { break-after: auto; page-break-after: auto; }
    .label { border: none !important; }
  }
</style>
</head>
<body>
  <div class="controls no-print">
    <div class="top">
      <h1>Print Labels</h1>
      <div>
        <a href="/tags">Tags</a>
        <a href="/">All Machines</a>
      </div>
    </div>
    <form method="GET" action="/print">
      <div class="form-row">
        <div class="field" style="flex:1; min-width:240px;">
          <label>Label Template</label>
          <select name="tpl">
            {{range .Templates}}
            <option value="{{.ID}}" {{if eq .ID $.Tpl.ID}}selected{{end}}>{{.Name}}</option>
            {{end}}
          </select>
        </div>
        <div class="field" style="width:130px;">
          <label>Skip First N</label>
          <input type="number" name="skip" min="0" max="64" value="{{.Skip}}">
        </div>
        <div class="field" style="width:170px;">
          <label>Tag Source</label>
          <select name="mode" onchange="this.form.submit()">
            <option value="existing" {{if eq .Mode "existing"}}selected{{end}}>Existing Tags</option>
            <option value="range" {{if eq .Mode "range"}}selected{{end}}>Numbered Range</option>
            <option value="custom" {{if eq .Mode "custom"}}selected{{end}}>Custom List</option>
          </select>
        </div>
      </div>

      {{if eq .Mode "existing"}}
      <div class="field" style="margin-bottom:12px;">
        <label>Select Existing Tags</label>
        <div class="checks">
          {{range .AllTags}}
          <label class="check-pill">
            <input type="checkbox" name="pick" value="{{.Tag}}" {{if index $.Picked .Tag}}checked{{end}}>
            <span>#{{.Tag}} ({{.NodeName}})</span>
          </label>
          {{else}}
          <span style="color:#94a3b8; font-size:0.88rem;">No linked tags yet. Switch Tag Source to "Numbered Range" or "Custom List" to pre-print stickers.</span>
          {{end}}
        </div>
      </div>
      {{else if eq .Mode "range"}}
      <div class="form-row">
        <div class="field" style="width:120px;">
          <label>Prefix (opt)</label>
          <input type="text" name="prefix" value="{{.Prefix}}" placeholder="e.g. lab-">
        </div>
        <div class="field" style="width:100px;">
          <label>Start #</label>
          <input type="number" name="start" min="0" value="{{.Start}}">
        </div>
        <div class="field" style="width:100px;">
          <label>Count</label>
          <input type="number" name="count" min="1" max="130" value="{{.Count}}">
        </div>
        <div class="field" style="width:100px;">
          <label>Zero Pad</label>
          <input type="number" name="pad" min="1" max="4" value="{{.Pad}}">
        </div>
      </div>
      {{else}}
      <div class="field" style="margin-bottom:12px;">
        <label>Comma-Separated Tags</label>
        <input type="text" name="custom" value="{{.Custom}}" placeholder="nas, pihole, frigate, 01, 02">
      </div>
      {{end}}

      <div class="actions">
        <button type="submit" class="btn">Update Preview</button>
        <button type="button" class="btn btn-print" onclick="window.print()">Print ({{.TotalLabels}} labels)</button>
        <span class="tip">Browser print settings: <strong>Scale 100%</strong>, <strong>Margins: None</strong>. Test on plain paper first.</span>
      </div>
    </form>
  </div>

  <div class="preview-wrap">
    {{range .Pages}}
    <div class="sheet">
      {{range .}}
        {{if .}}
        <div class="label">
          <img src="/qr/{{.}}.png" alt="#{{.}}">
          <div class="label-text">
            <div class="label-tag">#{{.}}</div>
            <div class="label-sub">/t/{{.}}</div>
          </div>
        </div>
        {{else}}
        <div class="label blank"></div>
        {{end}}
      {{end}}
    </div>
    {{end}}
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
  .top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; }
  h1 { font-size: 1.4rem; margin: 0; }
  a.nav-btn { background: #1e293b; border: 1px solid #334155; color: #38bdf8; padding: 6px 12px; border-radius: 8px; font-size: 0.88rem; text-decoration: none; }
  a.nav-btn:hover { border-color: #38bdf8; }
  a.item { display: flex; justify-content: space-between; align-items: center; background: #1e293b; padding: 14px 16px; border-radius: 10px; margin-bottom: 10px; text-decoration: none; color: inherit; }
  .title-row { display: flex; align-items: center; gap: 8px; }
  .tag { font-size: 0.72rem; font-weight: 600; background: #1e3a8a; color: #93c5fd; padding: 2px 7px; border-radius: 999px; }
  .meta { font-size: 0.85rem; color: #94a3b8; margin-top: 2px; }
  .dot { width: 10px; height: 10px; border-radius: 50%; flex-shrink: 0; }
  .ok { background: #34d399; }
  .bad { background: #f87171; }
</style>
</head>
<body>
  <div class="wrap">
    <div class="top">
      <h1>My Machines</h1>
      <a class="nav-btn" href="/tags">Tags &amp; QR</a>
    </div>
    {{range .}}
    <a class="item" href="{{if .Tag}}/t/{{.Tag}}{{else}}/n/{{.Node.ID}}{{end}}">
      <div>
        <div class="title-row">
          <strong>{{.Node.DisplayName}}</strong>
          {{if .Tag}}<span class="tag">#{{.Tag}}</span>{{end}}
        </div>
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

const pwaHead = `<link rel="manifest" href="/manifest.json">
<meta name="theme-color" content="#0f172a">
<link rel="icon" type="image/png" href="/icon-192.png">
<link rel="apple-touch-icon" href="/icon-192.png">
<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">`

const pwaScript = `<script>if('serviceWorker' in navigator){navigator.serviceWorker.register('/sw.js').catch(()=>{});}</script>`

const manifestJSON = `{
  "name": "Dogtag",
  "short_name": "Dogtag",
  "description": "Machine status & QR inventory",
  "start_url": "/",
  "scope": "/",
  "display": "standalone",
  "background_color": "#0f172a",
  "theme_color": "#0f172a",
  "icons": [
    {
      "src": "/icon-192.png",
      "sizes": "192x192",
      "type": "image/png",
      "purpose": "any maskable"
    },
    {
      "src": "/icon-512.png",
      "sizes": "512x512",
      "type": "image/png",
      "purpose": "any maskable"
    }
  ]
}`

const serviceWorkerJS = `self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()));
self.addEventListener('fetch', (e) => {
  e.respondWith(fetch(e.request));
});`

func withPWA(raw string) string {
	raw = strings.Replace(raw, "</head>", pwaHead+"\n</head>", 1)
	return strings.Replace(raw, "</body>", pwaScript+"\n</body>", 1)
}

func makeIconPNG(size int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	bg := color.RGBA{0x0f, 0x17, 0x2a, 0xff}     // #0f172a
	fg := color.RGBA{0xf8, 0xfa, 0xfc, 0xff}     // #f8fafc
	accent := color.RGBA{0x38, 0xbd, 0xf8, 0xff} // #38bdf8

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetRGBA(x, y, bg)
		}
	}

	// 7x7 QR-style icon centered inside the maskable safe zone
	pattern := []string{
		"###.###",
		"#.#.#.#",
		"###.###",
		".......",
		"###.A.A",
		"#.#..A.",
		"###.A.A",
	}
	cell := (size * 56 / 100) / 7
	offset := (size - cell*7) / 2

	for row, line := range pattern {
		for col, ch := range line {
			if ch == '.' {
				continue
			}
			c := fg
			if ch == 'A' {
				c = accent
			}
			x0, y0 := offset+col*cell, offset+row*cell
			for y := y0; y < y0+cell; y++ {
				for x := x0; x < x0+cell; x++ {
					img.SetRGBA(x, y, c)
				}
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func main() {
	port := envOr("PORT", "8080")
	publicURL := os.Getenv("PUBLIC_URL")
	token := os.Getenv("DOGTAG_API_TOKEN")
	if token == "" {
		token = os.Getenv("API_TOKEN")
	}
	dataFile := envOr("DATA_FILE", "/data/nodes.json")
	tagsFile := envOr("TAGS_FILE", "/data/tags.json")
	staleMins, _ := strconv.Atoi(envOr("STALE_MINUTES", "15"))
	staleThreshold := time.Duration(staleMins) * time.Minute

	store := NewStore(dataFile, tagsFile)
	nodeTmpl := template.Must(template.New("node").Parse(withPWA(nodePageHTML)))
	claimTmpl := template.Must(template.New("claim").Parse(withPWA(claimPageHTML)))
	tagsTmpl := template.Must(template.New("tags").Parse(withPWA(tagsPageHTML)))
	printTmpl := template.Must(template.New("print").Parse(withPWA(printPageHTML)))
	indexTmpl := template.Must(template.New("index").Parse(withPWA(indexPageHTML)))
	// nodeTmpl := template.Must(template.New("node").Parse(nodePageHTML))
	// claimTmpl := template.Must(template.New("claim").Parse(claimPageHTML))
	// tagsTmpl := template.Must(template.New("tags").Parse(tagsPageHTML))
	// printTmpl := template.Must(template.New("print").Parse(printPageHTML))
	// indexTmpl := template.Must(template.New("index").Parse(indexPageHTML))

	mux := http.NewServeMux()
	icon192 := makeIconPNG(192)
	icon512 := makeIconPNG(512)

	mux.HandleFunc("GET /manifest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		_, _ = w.Write([]byte(manifestJSON))
	})

	mux.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(serviceWorkerJS))
	})

	mux.HandleFunc("GET /icon-192.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(icon192)
	})

	mux.HandleFunc("GET /icon-512.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(icon512)
	})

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

	mux.HandleFunc("GET /qr/{file}", func(w http.ResponseWriter, r *http.Request) {
		tag := strings.TrimSuffix(r.PathValue("file"), ".png")
		if tag == "" {
			http.NotFound(w, r)
			return
		}
		targetURL := baseURL(r, publicURL) + "/t/" + tag
		png, err := qrcode.Encode(targetURL, qrcode.Highest, 256)
		if err != nil {
			http.Error(w, "qr generation error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(png)
	})

	renderNode := func(w http.ResponseWriter, r *http.Request, n Node, tag string) {
		ago := time.Since(n.LastSeen).Round(time.Second)
		tagURL := ""
		if tag != "" {
			tagURL = baseURL(r, publicURL) + "/t/" + tag
		}
		data := struct {
			Node    Node
			Tag     string
			TagURL  string
			IsStale bool
			Ago     string
		}{n, tag, tagURL, ago > staleThreshold, ago.String()}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = nodeTmpl.Execute(w, data)
	}

	mux.HandleFunc("GET /n/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		n, ok := store.Get(id)
		if !ok {
			http.Error(w, "machine not found", http.StatusNotFound)
			return
		}
		renderNode(w, r, n, store.TagForNode(id))
	})

	mux.HandleFunc("GET /tags", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = tagsTmpl.Execute(w, store.AllTags())
	})

	mux.HandleFunc("GET /tags/open", func(w http.ResponseWriter, r *http.Request) {
		tag := strings.TrimSpace(r.URL.Query().Get("tag"))
		if tag == "" {
			http.Redirect(w, r, "/tags", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/t/"+tag, http.StatusSeeOther)
	})

	mux.HandleFunc("GET /print", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		tpl := findTemplate(q.Get("tpl"))
		skip, _ := strconv.Atoi(q.Get("skip"))
		if skip < 0 {
			skip = 0
		}
		allTags := store.AllTags()
		mode := q.Get("mode")
		if mode == "" {
			if len(allTags) > 0 {
				mode = "existing"
			} else {
				mode = "range"
			}
		}

		prefix := q.Get("prefix")
		start, err := strconv.Atoi(q.Get("start"))
		if err != nil {
			start = 1
		}
		count, err := strconv.Atoi(q.Get("count"))
		if err != nil || count < 1 {
			count = tpl.Cols * tpl.Rows
		}
		pad, err := strconv.Atoi(q.Get("pad"))
		if err != nil || pad < 1 {
			pad = 2
		}
		custom := q.Get("custom")

		picked := make(map[string]bool)
		var labels []string

		switch mode {
		case "existing":
			picks := q["pick"]
			if len(picks) == 0 && !q.Has("tpl") {
				for _, t := range allTags {
					picked[t.Tag] = true
					labels = append(labels, t.Tag)
				}
			} else {
				for _, p := range picks {
					picked[p] = true
					labels = append(labels, p)
				}
			}
		case "range":
			for i := 0; i < count; i++ {
				labels = append(labels, fmt.Sprintf("%s%0*d", prefix, pad, start+i))
			}
		case "custom":
			for _, part := range strings.Split(custom, ",") {
				if t := strings.TrimSpace(part); t != "" {
					labels = append(labels, t)
				}
			}
		}

		perPage := tpl.Cols * tpl.Rows
		var cells []string
		if perPage > 1 {
			for i := 0; i < skip; i++ {
				cells = append(cells, "")
			}
		}
		cells = append(cells, labels...)

		var pages [][]string
		for i := 0; i < len(cells); i += perPage {
			end := i + perPage
			if end > len(cells) {
				end = len(cells)
			}
			pages = append(pages, cells[i:end])
		}

		dynCSS := template.CSS(fmt.Sprintf(`
@page { size: %s; margin: 0; }
.sheet {
  width: %.2fmm;
  height: %.2fmm;
  padding-top: %.2fmm;
  padding-left: %.2fmm;
  display: grid;
  grid-template-columns: repeat(%d, %.2fmm);
  grid-template-rows: repeat(%d, %.2fmm);
  column-gap: %.2fmm;
  row-gap: %.2fmm;
  align-content: start;
}
.label { width: %.2fmm; height: %.2fmm; }
.label img { width: %.2fmm; height: %.2fmm; }
.label-tag { font-size: %s; }
`, tpl.PageSize, tpl.PageW, tpl.PageH, tpl.MarginTop, tpl.MarginLeft,
			tpl.Cols, tpl.LabelW, tpl.Rows, tpl.LabelH, tpl.GapX, tpl.GapY,
			tpl.LabelW, tpl.LabelH, tpl.QRSize, tpl.QRSize, tpl.FontSize))

		data := struct {
			Templates   []LabelTemplate
			Tpl         LabelTemplate
			Skip        int
			Mode        string
			AllTags     []TagEntry
			Picked      map[string]bool
			Prefix      string
			Start       int
			Count       int
			Pad         int
			Custom      string
			Pages       [][]string
			TotalLabels int
			DynamicCSS  template.CSS
		}{
			Templates:   labelTemplates,
			Tpl:         tpl,
			Skip:        skip,
			Mode:        mode,
			AllTags:     allTags,
			Picked:      picked,
			Prefix:      prefix,
			Start:       start,
			Count:       count,
			Pad:         pad,
			Custom:      custom,
			Pages:       pages,
			TotalLabels: len(labels),
			DynamicCSS:  dynCSS,
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = printTmpl.Execute(w, data)
	})

	mux.HandleFunc("GET /t/{tag}", func(w http.ResponseWriter, r *http.Request) {
		tag := r.PathValue("tag")
		if nodeID, ok := store.GetTag(tag); ok {
			if n, found := store.Get(nodeID); found {
				renderNode(w, r, n, tag)
				return
			}
		}
		type pickItem struct {
			Node        Node
			ExistingTag string
		}
		all := store.All()
		items := make([]pickItem, 0, len(all))
		for _, n := range all {
			items = append(items, pickItem{Node: n, ExistingTag: store.TagForNode(n.ID)})
		}
		data := struct {
			Tag    string
			TagURL string
			Items  []pickItem
		}{tag, baseURL(r, publicURL) + "/t/" + tag, items}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = claimTmpl.Execute(w, data)
	})

	mux.HandleFunc("POST /t/{tag}/bind", func(w http.ResponseWriter, r *http.Request) {
		tag := r.PathValue("tag")
		nodeID := r.FormValue("node_id")
		if nodeID == "" {
			http.Error(w, "missing node_id", http.StatusBadRequest)
			return
		}
		if err := store.BindTag(tag, nodeID); err != nil {
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/t/"+tag, http.StatusSeeOther)
	})

	mux.HandleFunc("POST /t/{tag}/unbind", func(w http.ResponseWriter, r *http.Request) {
		tag := r.PathValue("tag")
		if err := store.UnbindTag(tag); err != nil {
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/t/"+tag, http.StatusSeeOther)
	})

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		type view struct {
			Node    Node
			Tag     string
			IsStale bool
			Ago     string
		}
		all := store.All()
		items := make([]view, 0, len(all))
		for _, n := range all {
			ago := time.Since(n.LastSeen).Round(time.Second)
			items = append(items, view{n, store.TagForNode(n.ID), ago > staleThreshold, ago.String()})
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = indexTmpl.Execute(w, items)
	})

	log.Printf("Listening on :%s (nodes: %s, tags: %s)", port, dataFile, tagsFile)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
