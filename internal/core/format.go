package core

import (
	"fmt"
	"strconv"
	"time"
)

const bytesPerTB = 1024.0 * 1024.0 * 1024.0 * 1024.0

// FormatDuration renders an elapsed time the way the status lines show it.
func FormatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// HumanBytes renders a size in binary units.
func HumanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// EstimateCost returns the rough charge for the scanned bytes. Athena bills a
// minimum of 10 MB per query.
func EstimateCost(scanned int64, price float64) float64 {
	const minimumBilled = 10 * 1024 * 1024
	if scanned < minimumBilled {
		scanned = minimumBilled
	}
	return float64(scanned) / bytesPerTB * price
}
