package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func TestMemoryPercentPrefersCgroupLimit(t *testing.T) {
	proc := writeFiles(t, map[string]string{"meminfo": "MemTotal: 1000 kB\nMemFree: 1 kB\nMemAvailable: 900 kB\n"})
	tests := []struct {
		name, limit string
		want        float32
	}{
		{name: "limited container", limit: "400\n", want: 75},
		{name: "no limit", limit: "max\n", want: 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cgroup := writeFiles(t, map[string]string{"memory.max": tt.limit, "memory.current": "300\n"})
			if got := (usageReader{procDir: proc, cgroupDir: cgroup}).memoryPercent(); got != tt.want {
				t.Errorf("memory = %v%%, want %v%%", got, tt.want)
			}
		})
	}
}

func TestCgroupCPULimit(t *testing.T) {
	tests := map[string]struct {
		cores float64
		ok    bool
	}{
		"150000 100000\n": {cores: 1.5, ok: true},
		"max 100000\n":    {},
		"":                {},
	}
	for content, want := range tests {
		cgroup := writeFiles(t, map[string]string{"cpu.max": content})
		cores, ok := usageReader{cgroupDir: cgroup}.cgroupCPULimit()
		if cores != want.cores || ok != want.ok {
			t.Errorf("cpu.max %q: got %v, %v; want %v, %v", content, cores, ok, want.cores, want.ok)
		}
	}
}

func TestMachineCPUTicks(t *testing.T) {
	proc := writeFiles(t, map[string]string{"stat": "cpu  10 20 30 40 0\ncpu0 1 1 1 1 1\n"})
	if idle, total := (usageReader{procDir: proc}).machineCPUTicks(); idle != 40 || total != 100 {
		t.Errorf("idle = %v, total = %v; want 40 and 100", idle, total)
	}
}

func TestUsageWithoutLinuxFilesIsZero(t *testing.T) {
	usage := usageReader{procDir: t.TempDir(), cgroupDir: t.TempDir()}
	if cpu, memory := usage.cpuPercent(), usage.memoryPercent(); cpu != 0 || memory != 0 {
		t.Errorf("cpu = %v, memory = %v; want 0", cpu, memory)
	}
}
