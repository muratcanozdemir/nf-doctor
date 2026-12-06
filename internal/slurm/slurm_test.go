package slurm

import "testing"

func TestSeconds(t *testing.T) {
	for in, want := range map[string]int{"90": 5400, "1:30": 90, "1:00:00": 3600, "2-00:00:00": 172800, "1-2": 93600, "00:00:05.123": 5} {
		if got, ok := Seconds(in); !ok || got != want {
			t.Errorf("%s: got %d %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "x", "1:2:3:4", "UNLIMITED"} {
		if _, ok := Seconds(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if got := FormatSeconds(93784); got != "1-02:03:04" {
		t.Error(got)
	}
}

func TestMB(t *testing.T) {
	for in, want := range map[string]float64{"300M": 300, "1G": 1024, "261496K": 255.367, "4000Mn": 4000, "2Gc": 2048, "1T": 1048576, "512": 512} {
		if got, ok := MB(in); !ok || got < want-0.01 || got > want+0.01 {
			t.Errorf("%s: got %v %v", in, got, ok)
		}
	}
	if _, ok := MB(""); ok {
		t.Error("empty accepted")
	}
	for mb, want := range map[float64]string{2048: "2.0 GB", 300: "300 MB", 0.5: "512 KB"} {
		if got := HumanMB(mb); got != want {
			t.Errorf("%v: %s", mb, got)
		}
	}
}

func TestPending(t *testing.T) {
	for reason, never := range map[string]bool{
		"QOSMaxCpuPerJobLimit": true, "InvalidQOS": true, "PartitionTimeLimit": true,
		"Priority": false, "QOSMaxJobsPerUserLimit": false, "ReqNodeNotAvail": false, "Something": false,
	} {
		if NeverStarts(reason) != never {
			t.Errorf("%s", reason)
		}
	}
	if PendingMeaning("Priority") == "" || PendingMeaning("QOSMaxGRESPerJob") == "" || PendingMeaning("Unheard") != "" {
		t.Error("meanings")
	}
}
