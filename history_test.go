package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryPersistence(t *testing.T) {
	// nested dir does not exist yet: add() must create it
	path := filepath.Join(t.TempDir(), "sub", "history.json")

	h := newHistoryManager(path)
	h.add(historyItem{ID: "1", Direction: "send", Status: "completed",
		Files: []historyFile{{Name: "a.txt", Size: 3}}})
	h.add(historyItem{ID: "2", Direction: "receive", Status: "error", Error: "boom"})

	// a fresh manager on the same file sees the saved entries, newest first
	h2 := newHistoryManager(path)
	items := h2.list()
	if len(items) != 2 {
		t.Fatalf("loaded %d entries, want 2", len(items))
	}
	if items[0].ID != "2" || items[1].ID != "1" {
		t.Fatalf("wrong order: %+v", items)
	}
	if items[1].Files[0].Name != "a.txt" || items[1].Files[0].Size != 3 {
		t.Fatalf("files did not round-trip: %+v", items[1].Files)
	}

	// clear removes entries and persists the removal
	h2.clear()
	if items := newHistoryManager(path).list(); len(items) != 0 {
		t.Fatalf("expected empty history after clear, got %+v", items)
	}
}

func TestHistoryCap(t *testing.T) {
	h := newHistoryManager("")
	for range maxHistoryItems + 10 {
		h.add(historyItem{Direction: "send", Status: "completed"})
	}
	if got := len(h.list()); got != maxHistoryItems {
		t.Fatalf("history length: got %d, want capped %d", got, maxHistoryItems)
	}
}

func TestHistoryIgnoresCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if items := newHistoryManager(path).list(); len(items) != 0 {
		t.Fatalf("corrupt file should load as empty, got %+v", items)
	}
}

// Pre-rename history files must load and be rewritten under the new name.
func TestHistoryLegacyMigration(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "croc-gui-history.json")
	current := filepath.Join(dir, "croc-desktop-history.json")
	payload := `[{"id":"old","direction":"send","status":"completed"}]`
	if err := os.WriteFile(legacy, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newHistoryManager(current)
	items := h.list()
	if len(items) != 1 || items[0].ID != "old" {
		t.Fatalf("legacy history not loaded: %+v", items)
	}
	if _, err := os.Stat(current); err != nil {
		t.Fatalf("expected migration write to %s: %v", current, err)
	}
	_ = os.Remove(legacy)
	h2 := newHistoryManager(current)
	if got := h2.list(); len(got) != 1 || got[0].ID != "old" {
		t.Fatalf("post-migration load failed: %+v", got)
	}
}

func TestTruncateText(t *testing.T) {
	short := "hello"
	if got := truncateText(short, 10); got != short {
		t.Fatalf("short text changed: %q", got)
	}
	long := strings.Repeat("x", maxHistoryText*2)
	got := truncateText(long, maxHistoryText)
	if len([]rune(got)) != maxHistoryText+1 || !strings.HasSuffix(got, "…") {
		t.Fatalf("truncation wrong: len=%d", len([]rune(got)))
	}
	// multibyte runes must not be split
	mb := strings.Repeat("🐊", maxHistoryText+1)
	if got := truncateText(mb, maxHistoryText); len([]rune(got)) != maxHistoryText+1 {
		t.Fatalf("multibyte truncation split runes: len=%d", len([]rune(got)))
	}
}

func TestBuildHistoryItem(t *testing.T) {
	accept := &acceptPayload{
		TotalSize: 12,
		Files: []fileEntry{
			{Name: "a.txt", Size: 5},
			{Name: "b.png", Folder: "sub", Size: 7},
		},
	}

	// sender, files
	it := buildHistoryItem(true, "completed", "", nil, donePayload{}, "",
		[]historyFile{{Name: "a.txt", Size: 5}, {Name: "sub/b.png", Size: 7}}, 2, 12, "")
	if it.Direction != "send" || it.IsText || len(it.Files) != 2 || it.TotalSize != 12 {
		t.Errorf("sender file entry wrong: %+v", it)
	}

	// sender, text (files must be suppressed)
	it = buildHistoryItem(true, "completed", "", nil, donePayload{}, "/tmp",
		[]historyFile{{Name: "croc-text-123", Size: 5}}, 1, 5, "hello")
	if !it.IsText || it.Text != "hello" || len(it.Files) != 0 {
		t.Errorf("sender text entry wrong: %+v", it)
	}

	// receiver, files — what was written, under the names it was written with
	written := donePayload{Files: []receivedFile{
		{Name: "a (1).txt", Path: "/dl/a (1).txt", Size: 5},
		{Name: "sub/b.png", Path: "/dl/sub/b.png", Size: 7},
	}}
	it = buildHistoryItem(false, "completed", "", accept, written, "/dl", nil, 0, 0, "")
	if it.Direction != "receive" || it.Dir != "/dl" || len(it.Files) != 2 || it.Files[0].Name != "a (1).txt" ||
		it.Files[1].Name != "sub/b.png" || it.TotalSize != 12 || it.TotalFiles != 2 {
		t.Errorf("receiver file entry wrong: %+v", it)
	}

	// receiver, cancelled — the offer is recorded
	it = buildHistoryItem(false, "cancelled", "", accept, donePayload{}, "/dl", nil, 0, 0, "")
	if len(it.Files) != 2 || it.Files[1].Name != "sub/b.png" || it.TotalSize != 12 {
		t.Errorf("cancelled receive entry wrong: %+v", it)
	}

	// receiver, text — wrapper file suppressed, snippet kept
	it = buildHistoryItem(false, "completed", "", accept,
		donePayload{IsText: true, Text: "hi there"}, "/dl", nil, 0, 0, "")
	if !it.IsText || it.Text != "hi there" || len(it.Files) != 0 || it.TotalFiles != 0 {
		t.Errorf("receiver text entry wrong: %+v", it)
	}

	// error keeps the message and direction
	it = buildHistoryItem(true, "error", "boom", nil, donePayload{}, "", nil, 0, 0, "")
	if it.Status != "error" || it.Error != "boom" || it.Direction != "send" {
		t.Errorf("error entry wrong: %+v", it)
	}
}

func TestBuildHistoryItemFileCap(t *testing.T) {
	var accept acceptPayload
	var written donePayload
	for range maxHistoryFiles + 10 {
		accept.Files = append(accept.Files, fileEntry{Name: "f.txt", Size: 1})
		written.Files = append(written.Files, receivedFile{Name: "f.txt", Path: "/dl/f.txt", Size: 1})
	}
	it := buildHistoryItem(false, "completed", "", &accept, written, "/dl", nil, 0, 0, "")
	if len(it.Files) != maxHistoryFiles {
		t.Fatalf("files not capped: got %d, want %d", len(it.Files), maxHistoryFiles)
	}
	if it.TotalFiles != maxHistoryFiles+10 {
		t.Fatalf("total lost: got %d, want %d", it.TotalFiles, maxHistoryFiles+10)
	}
}

func TestGetFileDataURLSniffing(t *testing.T) {
	// an unknown extension must fall back to content sniffing
	dir := t.TempDir()
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0, 0, 0, 0, 0}
	path := filepath.Join(dir, "no-extension")
	if err := os.WriteFile(path, png, 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	u, err := a.GetFileDataURL(path)
	if err != nil {
		t.Fatalf("GetFileDataURL: %v", err)
	}
	if !strings.HasPrefix(u, "data:image/png;base64,") {
		t.Fatalf("sniffing failed, got prefix %q", u[:30])
	}
}
