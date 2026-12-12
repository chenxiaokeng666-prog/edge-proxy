package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const cpuSampleTime = 200 * time.Millisecond

// usageReader reports resource usage on a 0-100 scale.
//
// /proc describes the whole machine even inside a container, which would make
// every container on one host look equally busy. Where a cgroup limit exists,
// usage is measured against that limit instead.
type usageReader struct {
	procDir   string
	cgroupDir string
}

var systemUsage = usageReader{procDir: "/proc", cgroupDir: "/sys/fs/cgroup"}

func (u usageReader) cpuPercent() float32 {
	if cores, ok := u.cgroupCPULimit(); ok {
		before, start := u.cgroupCPUTime(), time.Now()
		time.Sleep(cpuSampleTime)
		used := u.cgroupCPUTime() - before
		return percent(used.Seconds(), time.Since(start).Seconds()*cores)
	}

	idleBefore, totalBefore := u.machineCPUTicks()
	time.Sleep(cpuSampleTime)
	idleAfter, totalAfter := u.machineCPUTicks()
	total := totalAfter - totalBefore
	return percent(total-(idleAfter-idleBefore), total)
}

func (u usageReader) memoryPercent() float32 {
	if limit, err := strconv.ParseFloat(readFile(u.cgroupDir, "memory.max"), 64); err == nil {
		used, _ := strconv.ParseFloat(readFile(u.cgroupDir, "memory.current"), 64)
		return percent(used, limit)
	}

	info := readFields(u.procDir, "meminfo")
	total := info["MemTotal:"]
	return percent(total-info["MemAvailable:"], total)
}

// cgroupCPULimit returns the number of cores the cgroup may use. cpu.max holds
// "<quota> <period>", or "max <period>" when there is no limit.
func (u usageReader) cgroupCPULimit() (cores float64, ok bool) {
	quotaText, periodText, _ := strings.Cut(readFile(u.cgroupDir, "cpu.max"), " ")
	quota, quotaErr := strconv.ParseFloat(quotaText, 64)
	period, periodErr := strconv.ParseFloat(periodText, 64)
	if quotaErr != nil || periodErr != nil || period <= 0 {
		return 0, false
	}
	return quota / period, true
}

func (u usageReader) cgroupCPUTime() time.Duration {
	return time.Duration(readFields(u.cgroupDir, "cpu.stat")["usage_usec"]) * time.Microsecond
}

func (u usageReader) machineCPUTicks() (idle, total float64) {
	line, _, _ := strings.Cut(readFile(u.procDir, "stat"), "\n")
	for i, field := range strings.Fields(line) {
		value, err := strconv.ParseFloat(field, 64)
		if err != nil {
			continue // the "cpu" label
		}
		total += value
		if i == 4 {
			idle = value
		}
	}
	return idle, total
}

func percent(used, available float64) float32 {
	if available <= 0 {
		return 0
	}
	return float32(min(max(used/available*100, 0), 100))
}

func readFile(dir, name string) string {
	data, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(data))
}

// readFields parses files made of "name value" lines.
func readFields(dir, name string) map[string]float64 {
	values := make(map[string]float64)
	for line := range strings.Lines(readFile(dir, name)) {
		if fields := strings.Fields(line); len(fields) >= 2 {
			values[fields[0]], _ = strconv.ParseFloat(fields[1], 64)
		}
	}
	return values
}
