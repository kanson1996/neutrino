package node

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
)

func collectMetrics(cfg *config.NodeConfig, sessions int) protocol.Metrics {
	host, _ := os.Hostname()
	m := protocol.Metrics{
		Hostname: host,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Version:  protocol.Version,
		CPUCount: runtime.NumCPU(),
		Sessions: sessions,
	}
	if runtime.GOOS == "linux" {
		if b, err := os.ReadFile("/proc/loadavg"); err == nil {
			fields := strings.Fields(string(b))
			if len(fields) > 0 {
				m.Load1 = fields[0]
			}
		}
		if b, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				f := strings.Fields(line)
				if len(f) < 2 {
					continue
				}
				v, _ := strconv.ParseUint(f[1], 10, 64)
				switch f[0] {
				case "MemTotal:":
					m.MemTotal = v * 1024
				case "MemAvailable:":
					if m.MemTotal > v*1024 {
						m.MemUsed = m.MemTotal - v*1024
					}
				}
			}
		}
	}
	var st syscall.Statfs_t
	if syscall.Statfs(config.HomeDir(), &st) == nil {
		total := st.Blocks * uint64(st.Bsize)
		free := st.Bavail * uint64(st.Bsize)
		m.DiskTotal = total
		if total > free {
			m.DiskUsed = total - free
		}
	}
	if gpu := gpuInfo(); gpu != "" {
		m.GPU = gpu
	}
	return m
}

func commandVersion(bin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if len(line) > 80 {
		line = line[:80]
	}
	return line
}

func gpuInfo() string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi",
		"--query-gpu=name,utilization.gpu,memory.used,memory.total",
		"--format=csv,noheader,nounits").Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if line == "" {
		return ""
	}
	parts := strings.Split(line, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) >= 4 {
		return parts[0] + " · " + parts[1] + "% · " + parts[2] + "/" + parts[3] + " MB"
	}
	return line
}
