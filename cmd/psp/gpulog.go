package main

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func init() {
	register("gpulog", "gpulog --label X -- <command…>: run a command while logging nvidia-smi dmon, then summarise (bench/summarize.py)", runGPULog)
}

// runGPULog replaces the shell wrapper: nvidia-smi dmon → /srv/work/bench/logs/<label>_<ts>.csv,
// the command, then summarize.py → /srv/work/bench/results/<label>.json. SIGTERM is passed
// on to the command so that qctl preemption reaches it.
func runGPULog(args []string) error {
	label := ""
	var cmdArgs []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--label" && i+1 < len(args):
			label = args[i+1]
			i++
		case args[i] == "--":
			cmdArgs = args[i+1:]
			i = len(args)
		}
	}
	if label == "" || len(cmdArgs) == 0 {
		return fmt.Errorf("usage: psp gpulog --label X -- command …")
	}
	logDir := envOr("PSP_BENCH_LOGS", "/srv/work/bench/logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return err
	}
	csv := filepath.Join(logDir, fmt.Sprintf("%s_%s.csv", label, time.Now().Format("20060102-150405")))
	f, err := os.Create(csv)
	if err != nil {
		return err
	}
	dmon := exec.Command("nvidia-smi", "dmon", "-s", "pucvmt", "-d", "1", "-o", "T")
	dmon.Stdout = f
	if err := dmon.Start(); err != nil {
		f.Close()
		return fmt.Errorf("nvidia-smi dmon: %w", err)
	}
	cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, os.Interrupt)
	runErr := cmd.Start()
	if runErr == nil {
		go func() {
			for s := range sig {
				cmd.Process.Signal(s)
			}
		}()
		runErr = cmd.Wait()
	}
	signal.Stop(sig)
	dmon.Process.Signal(os.Interrupt)
	dmon.Wait()
	f.Close()
	summ := exec.Command("python3", "-I", envOr("PSP_BENCH_SUMMARIZE", filepath.Join(os.Getenv("HOME"), "tmobile-sandbox/bench/summarize.py")), csv, "--label", label)
	summ.Stdout, summ.Stderr = os.Stdout, os.Stderr
	if err := summ.Run(); err != nil {
		slog.Warn("summarize failed", "err", err)
	}
	return runErr
}
