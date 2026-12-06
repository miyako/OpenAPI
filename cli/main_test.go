package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionAndProbe(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"--version"}, bytes.NewReader(nil), &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (%s)", code, errBuf.String())
	}
	var ver map[string]any
	if err := json.Unmarshal(out.Bytes(), &ver); err != nil {
		t.Fatalf("invalid version json: %v", err)
	}
	if ver["version"] != version {
		t.Fatalf("expected version %s, got %v", version, ver["version"])
	}

	cases := []string{
		"world",
		"path with spaces",
		`quote " and \ slash`,
		"line\nbreak",
		"日本語",
		"$() ; & % !",
	}
	for _, tc := range cases {
		out.Reset()
		errBuf.Reset()
		code = run([]string{"probe", "--text", tc}, bytes.NewReader(nil), &out, &errBuf)
		if code != 0 {
			t.Fatalf("probe failed for %q: %s", tc, errBuf.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
			t.Fatalf("invalid probe json: %v", err)
		}
		if resp["text"] != tc || errBuf.Len() != 0 {
			t.Fatalf("mismatch for %q: got %v, stderr=%q", tc, resp["text"], errBuf.String())
		}
	}
}

func TestInspectGenerateValidateExportProtocol(t *testing.T) {
	projDir := filepath.Join("..", "examples", "demo-project")
	tmpDir := t.TempDir()
	specPath := filepath.Join(tmpDir, "spec.json")

	var out, errBuf bytes.Buffer
	if code := run([]string{"inspect", "--project", projDir, "--protocol"}, bytes.NewReader(nil), &out, &errBuf); code != 0 {
		t.Fatalf("inspect failed: %s", errBuf.String())
	}
	var inspectResp map[string]any
	if err := json.Unmarshal(out.Bytes(), &inspectResp); err != nil {
		t.Fatalf("invalid inspect JSON: %v", err)
	}
	if inspectResp["protocol"] != float64(1) {
		t.Fatalf("unexpected protocol version: %v", inspectResp["protocol"])
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"generate", "--project", projDir, "--output", specPath, "--format", "json", "--protocol"}, bytes.NewReader(nil), &out, &errBuf); code != 0 {
		t.Fatalf("generate failed: %s", errBuf.String())
	}
	if _, err := os.Stat(specPath); err != nil {
		t.Fatalf("expected generated file at %s: %v", specPath, err)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"validate", "--file", specPath, "--protocol"}, bytes.NewReader(nil), &out, &errBuf); code != 0 {
		t.Fatalf("validate failed: %s", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"export", "--file", specPath, "--target", "typescript", "--protocol"}, bytes.NewReader(nil), &out, &errBuf); code != 0 {
		t.Fatalf("export failed: %s", errBuf.String())
	}
	var expResp map[string]any
	if err := json.Unmarshal(out.Bytes(), &expResp); err != nil {
		t.Fatalf("invalid export JSON: %v", err)
	}
	if !strings.Contains(expResp["code"].(string), "interface Company") {
		t.Fatalf("expected Company interface in export output")
	}
}

func TestServeProtocolReadyAndStdinEOF(t *testing.T) {
	projDir := filepath.Join("..", "examples", "demo-project")

	pr, pw := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	var errBuf bytes.Buffer

	done := make(chan int, 1)
	go func() {
		done <- run([]string{"serve", "--project", projDir, "--listen", "127.0.0.1:0", "--protocol"}, pr, stdoutW, &errBuf)
		_ = stdoutW.Close()
	}()

	dec := json.NewDecoder(stdoutR)
	var ready map[string]any
	if err := dec.Decode(&ready); err != nil {
		_ = pw.Close()
		t.Fatalf("failed to read ready frame: %v (stderr=%s)", err, errBuf.String())
	}
	if ready["kind"] != "ready" {
		_ = pw.Close()
		t.Fatalf("expected ready kind, got %v", ready)
	}

	urlStr, _ := ready["url"].(string)
	healthURL := strings.TrimSuffix(urlStr, "/docs") + "/health"
	resp, err := http.Get(healthURL)
	if err != nil {
		_ = pw.Close()
		t.Fatalf("GET /health failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = pw.Close()
		t.Fatalf("expected 200 on /health, got %d", resp.StatusCode)
	}

	// Signal shutdown via stdin EOF
	_ = pw.Close()
	code := <-done
	if code != 0 {
		t.Fatalf("expected clean exit 0 on stdin EOF, got %d (%s)", code, errBuf.String())
	}
}

func TestListenValidationRejectsWildcard(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "--listen", "0.0.0.0:0", "--protocol"}, bytes.NewReader(nil), &out, &errBuf)
	if code != ExitInvalidArgs {
		t.Fatalf("expected exit 2, got %d", code)
	}
}
