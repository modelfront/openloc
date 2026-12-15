package extension

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/tetratelabs/wazero/experimental"
)

// memMeter allocates a sandbox's linear memories and counts the bytes they
// hold (their capacity): Extism does not show how much memory a module holds.
type memMeter struct{ bytes atomic.Int64 }

func (m *memMeter) size() int64 { return m.bytes.Load() }

// Allocate implements experimental.MemoryAllocator.
func (m *memMeter) Allocate(cap, max uint64) experimental.LinearMemory {
	m.bytes.Add(int64(cap))
	return &meteredMemory{meter: m, max: max, buf: make([]byte, 0, cap)}
}

type meteredMemory struct {
	meter *memMeter
	max   uint64
	buf   []byte
}

// Reallocate grows the memory to size bytes, keeping its content.
func (mm *meteredMemory) Reallocate(size uint64) []byte {
	if size > mm.max {
		return nil
	}
	old := cap(mm.buf)
	if size > uint64(old) {
		newCap := max(size, 2*uint64(cap(mm.buf)))
		newCap = min(newCap, mm.max)
		nb := make([]byte, size, newCap)
		copy(nb, mm.buf)
		mm.buf = nb
	} else {
		mm.buf = mm.buf[:size]
	}
	mm.meter.bytes.Add(int64(cap(mm.buf) - old))
	return mm.buf
}

// Free implements experimental.LinearMemory.
func (mm *meteredMemory) Free() {
	mm.meter.bytes.Add(-int64(cap(mm.buf)))
	mm.buf = nil
}

// MaxSandboxesFromMemory is the process-wide sandbox limit: 30% of the
// container's memory limit (of the machine's memory when there is none),
// divided by 10 MB per sandbox, and never below one full set.
func MaxSandboxesFromMemory() int { return maxSandboxesFor(memoryLimit(cgroupLimitFiles)) }

func maxSandboxesFor(limit uint64) int {
	return max(int(float64(limit)*sandboxMemoryShare/sandboxBytes), DefaultSandboxesPerOrg)
}

// cgroupLimitFiles hold the container's memory limit: cgroup v2, then v1.
var cgroupLimitFiles = []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"}

// memoryLimit reads the first limit in files, then the machine's memory;
// 2 GiB when it can read neither.
func memoryLimit(files []string) uint64 {
	for _, f := range files {
		if v, ok := readUint(f); ok && v < 1<<50 { // "max" or a huge number: no limit
			return v
		}
	}
	if v := machineMemory(); v > 0 {
		return v
	}
	return 2 << 30
}

func readUint(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return v, err == nil
}

// machineMemory is MemTotal from /proc/meminfo, 0 elsewhere.
func machineMemory() uint64 {
	if runtime.GOOS != "linux" {
		return 0
	}
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "MemTotal:"); ok {
			kb, err := strconv.ParseUint(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "kB")), 10, 64)
			if err == nil {
				return kb << 10
			}
		}
	}
	return 0
}
