package core

import "testing"

func TestLocalModels(t *testing.T) {
	t.Parallel()
	for i, m := range LocalModels {
		if got, ok := FindLocalModel(m.ID); !ok || got != m {
			t.Errorf("%s = %v", m.ID, got)
		}
		if i > 0 && m.Bytes < LocalModels[i-1].Bytes {
			t.Errorf("%s is not in the order of the sizes", m.Name)
		}
	}
	if m, ok := FindLocalModel("llama3.1:405b"); ok {
		t.Errorf("a model that is not in the list = %v", m)
	}
}

func TestSpaceOfADownload(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		bytes, free int64
		fits, full  bool
	}{
		{bytes: 2e9, free: 4e9, fits: true},
		{bytes: 2e9, free: 4e9 - 1},
		{bytes: 2e9, free: 1e9},
		{bytes: 2e9, free: 1e9 - 1, full: true},
		{bytes: 2e9, full: true},
	} {
		if fits, full := FitsDisk(x.bytes, x.free), DiskIsFull(x.free); fits != x.fits || full != x.full {
			t.Errorf("%d bytes with %d free: fits = %v, full = %v", x.bytes, x.free, fits, full)
		}
	}
}
