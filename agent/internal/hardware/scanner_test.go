package hardware

import (
	"os"
	"path/filepath"
	"testing"
)

func writeDevice(t *testing.T, root, event, name, vendor, product string) {
	t.Helper()
	base := filepath.Join(root, event, "device")
	if err := os.MkdirAll(filepath.Join(base, "id"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, value := range map[string]string{
		filepath.Join(base, "name"):          name,
		filepath.Join(base, "id", "vendor"):  vendor,
		filepath.Join(base, "id", "product"): product,
	} {
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScannerDetectorIgnoresOrdinaryKeyboard(t *testing.T) {
	root := t.TempDir()
	writeDevice(t, root, "event0", "AT Translated Set 2 keyboard", "0001", "0001")
	status := newScannerDetector(root, nil).Status()
	if status.Connected || len(status.Devices) != 0 {
		t.Fatalf("ordinary keyboard detected as scanner: %#v", status)
	}
}

func TestScannerDetectorMatchesScannerName(t *testing.T) {
	root := t.TempDir()
	writeDevice(t, root, "event4", "USB Barcode Scanner", "1a2b", "3c4d")
	status := newScannerDetector(root, nil).Status()
	if !status.Connected || len(status.Devices) != 1 || status.Devices[0].Event != "event4" {
		t.Fatalf("scanner not detected: %#v", status)
	}
}

func TestScannerDetectorMatchesConfiguredVIDPID(t *testing.T) {
	root := t.TempDir()
	writeDevice(t, root, "event7", "USB Keyboard", "05e0", "1200")
	status := newScannerDetector(root, []string{"05e0:1200"}).Status()
	if !status.Connected || len(status.Devices) != 1 {
		t.Fatalf("configured scanner not detected: %#v", status)
	}
}
