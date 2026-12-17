package core

import (
	"testing"
	"time"
)

func TestHumanBytes(t *testing.T) {
	if got := HumanBytes(512); got != "512 B" {
		t.Errorf("512: got = %q, want %q", got, "512 B")
	}
	if got := HumanBytes(1536); got != "1.50 KiB" {
		t.Errorf("1536: got = %q, want %q", got, "1.50 KiB")
	}
	if got := HumanBytes(3 * 1024 * 1024 * 1024); got != "3.00 GiB" {
		t.Errorf("3GiB: got = %q, want %q", got, "3.00 GiB")
	}
}

func TestEstimateCostUsesTheMinimumBilledSize(t *testing.T) {
	// Anything under 10 MB is billed as 10 MB.
	small := EstimateCost(1, 5.0)
	tenMB := EstimateCost(10*1024*1024, 5.0)
	if small != tenMB {
		t.Errorf("got = %v, want the same as the 10 MB estimate %v", small, tenMB)
	}
	oneTB := EstimateCost(bytesPerTB, 5.0)
	if oneTB != 5.0 {
		t.Errorf("1 TiB: got = %v, want 5", oneTB)
	}
}

func TestFormatDuration(t *testing.T) {
	if got := FormatDuration(2500 * time.Millisecond); got != "2.5s" {
		t.Errorf("got = %q, want %q", got, "2.5s")
	}
	if got := FormatDuration(95 * time.Second); got != "1m35s" {
		t.Errorf("got = %q, want %q", got, "1m35s")
	}
}
