package supervisor

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	containerNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9-_]{0,63}$`)
	pinnedImageRegex   = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*@sha256:[0-9a-f]{64}$`)
	containerUserRegex = regexp.MustCompile(`^[0-9]{1,10}(:[0-9]{1,10})?$`)
)

// validateContainerConfig enforces SEC-05 runtime invariants before any ctr
// invocation: digest-pinned image, no host network unless explicitly allowed
// by a trusted caller, mount sources/targets that cannot inject ctr mount
// options (no commas), and a numeric non-root-by-default user.
func validateContainerConfig(name string, cfg ContainerConfig) error {
	if !containerNameRegex.MatchString(name) {
		return fmt.Errorf("invalid container name %q", name)
	}
	if !pinnedImageRegex.MatchString(cfg.Image) {
		return fmt.Errorf("image %q is not digest-pinned (repo@sha256:<digest> required)", cfg.Image)
	}
	if cfg.NetworkMode == "host" && !cfg.AllowHostNetwork {
		return fmt.Errorf("host networking requires explicit operator approval")
	}
	switch cfg.NetworkMode {
	case "", "bridge", "none", "host":
	default:
		return fmt.Errorf("invalid network mode %q", cfg.NetworkMode)
	}
	if cfg.User != "" && !containerUserRegex.MatchString(cfg.User) {
		return fmt.Errorf("invalid container user %q (numeric uid[:gid] required)", cfg.User)
	}
	for _, m := range cfg.Mounts {
		if !filepath.IsAbs(m.Source) || strings.ContainsAny(m.Source, ",\x00\n\r") {
			return fmt.Errorf("invalid mount source %q", m.Source)
		}
		if err := validateMountTarget(m.Target); err != nil {
			return err
		}
	}
	for k := range cfg.Environment {
		if !envKeyRegex.MatchString(k) {
			return fmt.Errorf("invalid environment variable name %q", k)
		}
	}
	return nil
}

// ContainerdRuntime manages containers via containerd's control interface.
type ContainerdRuntime struct {
	socketPath string
	ctrBin     string
	namespace  string
}

// NewContainerdRuntime initializes the containerd runtime driver.
func NewContainerdRuntime(socketPath string) *ContainerdRuntime {
	if socketPath == "" {
		socketPath = "/run/containerd/containerd.sock"
	}
	return &ContainerdRuntime{
		socketPath: socketPath,
		ctrBin:     "ctr",
		namespace:  "domus",
	}
}

func (c *ContainerdRuntime) args(subcmd string, extra ...string) []string {
	base := []string{"--address", c.socketPath, "--namespace", c.namespace, subcmd}
	return append(base, extra...)
}

// EnsureContainer pulls the image and creates the container if not present.
func (c *ContainerdRuntime) EnsureContainer(ctx context.Context, name string, cfg ContainerConfig) error {
	if err := validateContainerConfig(name, cfg); err != nil {
		return err
	}
	// Check if container already exists
	checkCmd := exec.CommandContext(ctx, c.ctrBin, c.args("container", "info", name)...)
	if err := checkCmd.Run(); err == nil {
		return fmt.Errorf("container %s already exists; uninstall it before reinstalling so runtime settings cannot remain stale", name)
	}

	// Pull the digest-pinned image; failures are propagated (SEC-05) so a
	// stale/local image is never silently substituted.
	pullCmd := exec.CommandContext(ctx, c.ctrBin, c.args("image", "pull", cfg.Image)...)
	if out, err := pullCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("image pull failed (%w): %s", err, strings.TrimSpace(string(out)))
	}

	// Prepare create arguments
	createArgs := c.args("container", "create")
	for _, m := range cfg.Mounts {
		roFlag := "rw"
		if m.ReadOnly {
			roFlag = "ro"
		}
		createArgs = append(createArgs, "--mount", fmt.Sprintf("type=bind,src=%s,dst=%s,options=rbind:%s", m.Source, m.Target, roFlag))
	}

	for k, v := range cfg.Environment {
		createArgs = append(createArgs, "--env", fmt.Sprintf("%s=%s", k, v))
	}

	if cfg.ReadOnlyRoot {
		createArgs = append(createArgs, "--read-only")
	}
	if cfg.MemoryLimitMB > 0 {
		memoryBytes := cfg.MemoryLimitMB * 1024 * 1024
		createArgs = append(createArgs, "--memory-limit", strconv.FormatInt(memoryBytes, 10))
	}
	if cfg.CPULimit > 0 {
		const cpuPeriod = int64(100000) // 100 ms, expressed in microseconds.
		cpuQuota := int64(cfg.CPULimit * float64(cpuPeriod))
		if cpuQuota < 1 {
			return fmt.Errorf("invalid CPU limit %.2f: computed quota is below one microsecond", cfg.CPULimit)
		}
		createArgs = append(createArgs,
			"--cpu-period", strconv.FormatInt(cpuPeriod, 10),
			"--cpu-quota", strconv.FormatInt(cpuQuota, 10),
		)
	}
	// SEC-05 hardening: seccomp, all capabilities dropped, no new
	// privileges, and a non-root user unless explicitly configured.
	user := cfg.User
	if user == "" {
		user = "65534:65534"
	}
	createArgs = append(createArgs,
		"--seccomp",
		"--cap-drop", "ALL",
		"--no-new-privs",
		"--user", user,
	)
	if cfg.NetworkMode == "host" {
		createArgs = append(createArgs, "--net-host")
	}

	createArgs = append(createArgs, cfg.Image, name)
	createArgs = append(createArgs, cfg.Command...)

	cmd := exec.CommandContext(ctx, c.ctrBin, createArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("container create failed (%w): %s", err, string(out))
	}
	return nil
}

// StartContainer launches the container task in background mode.
func (c *ContainerdRuntime) StartContainer(ctx context.Context, name string) error {
	// Create and start the task
	cmd := exec.CommandContext(ctx, c.ctrBin, c.args("task", "start", "-d", name)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		// If task already exists, attempt to resume or re-run
		return fmt.Errorf("task start failed (%w): %s", err, string(out))
	}
	return nil
}

// StopContainer terminates the running container task.
func (c *ContainerdRuntime) StopContainer(ctx context.Context, name string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	termCmd := exec.CommandContext(ctx, c.ctrBin, c.args("task", "kill", "-s", "SIGTERM", name)...)
	termErr := termCmd.Run()
	status, statusErr := c.GetContainerStatus(ctx, name)
	if statusErr != nil {
		return fmt.Errorf("failed to inspect task %s after SIGTERM: %w", name, statusErr)
	}
	if termErr != nil && status.State == ContainerStateRunning {
		return fmt.Errorf("failed to send SIGTERM to task %s: %w", name, termErr)
	}

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for status.State == ContainerStateRunning {
		select {
		case <-ctx.Done():
			return fmt.Errorf("stopping task %s: %w", name, ctx.Err())
		case <-deadline.C:
			killCmd := exec.CommandContext(ctx, c.ctrBin, c.args("task", "kill", "-s", "SIGKILL", name)...)
			if out, err := killCmd.CombinedOutput(); err != nil {
				return fmt.Errorf("failed to force-kill task %s (%w): %s", name, err, strings.TrimSpace(string(out)))
			}
			// Give containerd a bounded period to report task termination.
			forceDeadline := time.NewTimer(2 * time.Second)
			defer forceDeadline.Stop()
			for {
				status, statusErr = c.GetContainerStatus(ctx, name)
				if statusErr != nil {
					return fmt.Errorf("failed to inspect task %s after SIGKILL: %w", name, statusErr)
				}
				if status.State != ContainerStateRunning {
					break
				}
				select {
				case <-ctx.Done():
					return fmt.Errorf("waiting for task %s termination: %w", name, ctx.Err())
				case <-forceDeadline.C:
					return fmt.Errorf("task %s is still running after SIGKILL", name)
				case <-ticker.C:
				}
			}
		case <-ticker.C:
			status, statusErr = c.GetContainerStatus(ctx, name)
			if statusErr != nil {
				return fmt.Errorf("failed to inspect task %s while stopping: %w", name, statusErr)
			}
		}
	}

	exists, err := c.taskExists(ctx, name)
	if err != nil {
		return fmt.Errorf("failed to check task %s before deletion: %w", name, err)
	}
	if !exists {
		return nil
	}
	deleteCmd := exec.CommandContext(ctx, c.ctrBin, c.args("task", "delete", name)...)
	if out, err := deleteCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to delete task %s (%w): %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (c *ContainerdRuntime) taskExists(ctx context.Context, name string) (bool, error) {
	cmd := exec.CommandContext(ctx, c.ctrBin, c.args("task", "ls")...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == name {
			return true, nil
		}
	}
	return false, nil
}

// GetContainerStatus queries the state of the container and task.
func (c *ContainerdRuntime) GetContainerStatus(ctx context.Context, name string) (ContainerStatus, error) {
	cmd := exec.CommandContext(ctx, c.ctrBin, c.args("task", "ls")...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ContainerStatus{Name: name, State: ContainerStateUnknown}, err
	}

	lines := strings.Split(string(out), "\n")
	for _, l := range lines {
		fields := strings.Fields(l)
		if len(fields) >= 3 && fields[0] == name {
			state := ContainerStateRunning
			if fields[2] == "STOPPED" {
				state = ContainerStateStopped
			}
			return ContainerStatus{
				Name:  name,
				State: state,
			}, nil
		}
	}
	return ContainerStatus{Name: name, State: ContainerStateStopped}, nil
}

// ListContainers returns all registered containers in the domus namespace.
func (c *ContainerdRuntime) ListContainers(ctx context.Context) ([]ContainerStatus, error) {
	cmd := exec.CommandContext(ctx, c.ctrBin, c.args("container", "ls", "-q")...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, err
	}

	names := strings.Fields(string(out))
	var result []ContainerStatus
	for _, n := range names {
		st, _ := c.GetContainerStatus(ctx, n)
		result = append(result, st)
	}
	return result, nil
}
