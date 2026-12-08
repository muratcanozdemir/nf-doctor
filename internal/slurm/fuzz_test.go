package slurm

import "testing"

func FuzzSeconds(f *testing.F) {
	for _, s := range []string{"30", "1:30", "01:02:03", "2-12", "2-12:30", "1-00:00:00", "00:00:01.234", "UNLIMITED", "", "-", "1:2:3:4", "9999999999999999999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		Seconds(s) // must not panic
	})
}

// What FormatSeconds writes, Seconds reads back.
func FuzzFormatSeconds(f *testing.F) {
	for _, n := range []int{0, 59, 3600, 86399, 86400, 1 << 30} {
		f.Add(n)
	}
	f.Fuzz(func(t *testing.T, n int) {
		if n < 0 || n > 1<<40 {
			return
		}
		if got, ok := Seconds(FormatSeconds(n)); !ok || got != n {
			t.Errorf("%d -> %q -> %d %v", n, FormatSeconds(n), got, ok)
		}
	})
}

func FuzzMB(f *testing.F) {
	for _, s := range []string{"300M", "1G", "261496K", "4000Mn", "2Gc", "1T", "512", "", "n", "1.5G", "-1G", "1e400G", "NaNG"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if mb, ok := MB(s); ok {
			_ = HumanMB(mb) // must not panic
		}
	})
}
