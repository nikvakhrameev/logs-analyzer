package logs

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

var friendlyWidths = []time.Duration{
	1 * time.Second,
	5 * time.Second,
	10 * time.Second,
	30 * time.Second,
	1 * time.Minute,
	5 * time.Minute,
	15 * time.Minute,
	1 * time.Hour,
}

func buildHistogram(entries []*parsedEntry, tr TimeRange) *histogram {
	if len(entries) <= 100 {
		return nil
	}

	span := tr.Span()
	if span <= 0 {
		return nil
	}

	rawWidth := span / 15
	bucketWidth := pickFriendlyWidth(rawWidth)
	bucketCount := int(span/bucketWidth) + 1

	counts := make([]int, bucketCount)
	for _, e := range entries {
		if e.timestamp.IsZero() {
			continue
		}
		idx := int(e.timestamp.Sub(tr.From) / bucketWidth)
		if idx < 0 {
			idx = 0
		}
		if idx >= bucketCount {
			idx = bucketCount - 1
		}
		counts[idx]++
	}

	spikes := detectSpikes(counts, tr.From, bucketWidth)

	return &histogram{
		bucketWidth: bucketWidth,
		counts:      counts,
		spikes:      spikes,
	}
}

func pickFriendlyWidth(raw time.Duration) time.Duration {
	for _, fw := range friendlyWidths {
		if fw >= raw {
			return fw
		}
	}
	return friendlyWidths[len(friendlyWidths)-1]
}

func detectSpikes(counts []int, from time.Time, bucketWidth time.Duration) []spike {
	var nonZero []int
	for _, c := range counts {
		if c > 0 {
			nonZero = append(nonZero, c)
		}
	}
	if len(nonZero) == 0 {
		return nil
	}

	sort.Ints(nonZero)
	median := nonZero[len(nonZero)/2]
	threshold := median * 5

	var spikes []spike
	for i, c := range counts {
		if c > threshold {
			t := from.Add(time.Duration(i) * bucketWidth)
			spikes = append(spikes, spike{
				bucketIdx: i,
				timeLabel: formatTimeOnly(t),
			})
		}
	}
	return spikes
}

func formatBucketWidth(d time.Duration) string {
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d >= time.Minute:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
}

func formatHistogram(h *histogram) string {
	if h == nil {
		return ""
	}

	var b strings.Builder
	fmt.Fprintf(&b, "timeline (bucket=%s):\n", formatBucketWidth(h.bucketWidth))
	b.WriteString("  ")
	for i, c := range h.counts {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%d", c)
	}

	for _, s := range h.spikes {
		fmt.Fprintf(&b, "\n  %s↑ spike ~%s", strings.Repeat(" ", countDigitsUpTo(h.counts, s.bucketIdx)), s.timeLabel)
	}

	return b.String()
}

func countDigitsUpTo(counts []int, idx int) int {
	n := 0
	for i := 0; i < idx; i++ {
		n += digitCount(counts[i]) + 1 // digits + space
	}
	return n
}

func digitCount(n int) int {
	if n == 0 {
		return 1
	}
	d := 0
	for v := n; v > 0; v /= 10 {
		d++
	}
	return d
}
