package logging

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoggingInitWriteAndNoDefaultCWD(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)

	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "hearsay.log")

	got, err := Init(logPath)
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if got != logPath {
		t.Fatalf("expected path %q, got %q", logPath, got)
	}

	log.Printf("Hearsay test log %d", 7)
	Close()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	if !strings.Contains(string(data), "Hearsay test log 7") {
		t.Errorf("expected log to contain message, got %q", string(data))
	}

	cwdLog := filepath.Join(cwd, "hearsay.log")
	if _, statErr := os.Stat(cwdLog); !os.IsNotExist(statErr) {
		t.Fatalf("expected no CWD hearsay.log by default, stat err=%v", statErr)
	}
}

func TestLoggingWithMirrorCWD(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)

	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "hearsay.log")

	if _, err := InitWithMirror(logPath, true); err != nil {
		t.Fatalf("InitWithMirror failed: %v", err)
	}
	log.Println("hearsay-cwd-mirror-line")
	Close()

	cwdLog := filepath.Join(cwd, "hearsay.log")
	data, err := os.ReadFile(cwdLog)
	if err != nil {
		t.Fatalf("read CWD mirror log: %v", err)
	}
	if !strings.Contains(string(data), "hearsay-cwd-mirror-line") {
		t.Errorf("expected CWD log to contain message, got %q", string(data))
	}
}

func TestRecoverAndLog(t *testing.T) {
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "panic.log")

	if _, err := Init(logPath); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer Close()

	func() {
		defer RecoverAndLog("hearsay-panic", false)
		panic("hearsay boom")
	}()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "hearsay boom") || !strings.Contains(content, "FATAL PANIC [hearsay-panic]") {
		t.Errorf("expected panic details in log, got %q", content)
	}
}
