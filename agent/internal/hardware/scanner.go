package hardware

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ScannerDevice struct {
	Event     string `json:"event"`
	Name      string `json:"name"`
	VendorID  string `json:"vendor_id,omitempty"`
	ProductID string `json:"product_id,omitempty"`
}

type ScannerStatus struct {
	Connected bool            `json:"connected"`
	Devices   []ScannerDevice `json:"devices"`
	Method    string          `json:"method"`
}

type ScannerDetector struct {
	sysClassInput string
	matchers      []string
}

var defaultScannerMatchers = []string{
	"barcode", "scanner", "honeywell", "datalogic", "newland",
	"metrologic", "symbol technologies", "zebra technologies",
}

func NewScannerDetector(matchers []string) *ScannerDetector {
	return newScannerDetector("/sys/class/input", matchers)
}

func newScannerDetector(sysClassInput string, matchers []string) *ScannerDetector {
	normalized := make([]string, 0, len(defaultScannerMatchers)+len(matchers))
	for _, matcher := range append(defaultScannerMatchers, matchers...) {
		matcher = strings.ToLower(strings.TrimSpace(matcher))
		if matcher != "" {
			normalized = append(normalized, matcher)
		}
	}
	return &ScannerDetector{sysClassInput: sysClassInput, matchers: normalized}
}

func (d *ScannerDetector) Status() ScannerStatus {
	status := ScannerStatus{Devices: []ScannerDevice{}, Method: "linux-sysfs"}
	events, err := filepath.Glob(filepath.Join(d.sysClassInput, "event*"))
	if err != nil {
		return status
	}
	for _, eventPath := range events {
		devicePath := filepath.Join(eventPath, "device")
		device := ScannerDevice{
			Event:     filepath.Base(eventPath),
			Name:      readTrimmed(filepath.Join(devicePath, "name")),
			VendorID:  readTrimmed(filepath.Join(devicePath, "id", "vendor")),
			ProductID: readTrimmed(filepath.Join(devicePath, "id", "product")),
		}
		if d.matches(device) {
			status.Devices = append(status.Devices, device)
		}
	}
	status.Connected = len(status.Devices) > 0
	return status
}

func (d *ScannerDetector) matches(device ScannerDevice) bool {
	haystack := strings.ToLower(strings.Join([]string{
		device.Name,
		device.VendorID + ":" + device.ProductID,
		fmt.Sprintf("%s:%s", strings.TrimPrefix(device.VendorID, "0x"), strings.TrimPrefix(device.ProductID, "0x")),
	}, " "))
	for _, matcher := range d.matchers {
		if strings.Contains(haystack, matcher) {
			return true
		}
	}
	return false
}

func readTrimmed(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
