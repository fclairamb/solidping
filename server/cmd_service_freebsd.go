//go:build freebsd

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	errServiceExists       = errors.New("service already exists")
	errServiceNotInstalled = errors.New("service is not installed")
	errRCNeedsRoot         = errors.New("an rc.d service is installed system-wide: run it as root (sudo or doas)")
)

// rcService is the rc.d script of name.
type rcService struct {
	name       string
	scriptPath string
}

func newRCService(name string) (rcService, error) {
	if err := checkRCName(name); err != nil {
		return rcService{}, err
	}

	return rcService{name: name, scriptPath: rcdScriptPath(name)}, nil
}

// run runs a command and folds its output into the error.
func (s rcService) run(ctx context.Context, name string, args ...string) error {
	out, err := runCommand(ctx, name, args...)
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}

	return nil
}

// service runs service(8) on the script.
func (s rcService) service(ctx context.Context, action string) error {
	return s.run(ctx, "service", s.name, action)
}

// installed fails when install has not written the script.
func (s rcService) installed() error {
	if _, err := os.Stat(s.scriptPath); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: no %s; install it with `solidping service install`", errServiceNotInstalled, s.scriptPath)
	} else if err != nil {
		return fmt.Errorf("check %s: %w", s.scriptPath, err)
	}

	return nil
}

// rcInstallPaths resolves and checks the binary and the data folder install
// writes into the script. Both end up in a shell command line, so they may not
// hold whitespace, quotes or backslashes.
func rcInstallPaths(dir string) (string, string, error) {
	exe, err := executablePath()
	if err != nil {
		return "", "", fmt.Errorf("locate solidping: %w", err)
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", fmt.Errorf("resolve data folder %s: %w", dir, err)
	}

	if err = checkSystemdPath(absDir); err != nil {
		return "", "", err
	}

	// The service runs the binary as another account, so only root may be
	// able to replace it.
	if exe, err = checkServiceBinary(exe, trustedUIDs()); err != nil {
		return "", "", err
	}

	if err = checkSystemdPath(exe); err != nil {
		return "", "", err
	}

	return exe, absDir, nil
}

func serviceInstall(ctx context.Context, name, dir string) error {
	if geteuid() != 0 {
		return errRCNeedsRoot
	}

	svc, err := newRCService(name)
	if err != nil {
		return err
	}

	exe, absDir, err := rcInstallPaths(dir)
	if err != nil {
		return err
	}

	if _, statErr := os.Stat(svc.scriptPath); statErr == nil {
		return fmt.Errorf("%w: %s; remove it first with `solidping service uninstall`", errServiceExists, svc.scriptPath)
	}

	owner, err := ensureServiceUser(ctx, absDir)
	if err != nil {
		return err
	}

	if !othersCanExecute(exe) {
		_, _ = fmt.Fprintf(os.Stderr, "Warning: user %s cannot run %s (a parent folder is private). "+
			"Move it first, for example to /usr/local/bin, then install again.\n", systemdServiceUser, exe)
	}

	if err = createSystemdServiceDir(absDir, owner); err != nil {
		return err
	}

	if err = writeConfigEnv(absDir, owner); err != nil {
		return err
	}

	if err = os.MkdirAll(filepath.Dir(svc.scriptPath), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(svc.scriptPath), err)
	}

	// It holds no secret: configuration goes in config.yml and config.env.
	// rc.d only runs scripts that are executable.
	script := rcdScript(exe, name, absDir)
	if err = os.WriteFile(svc.scriptPath, script, 0o555); err != nil {
		return fmt.Errorf("write %s: %w", svc.scriptPath, err)
	}

	if err = svc.run(ctx, "sysrc", name+"_enable=YES"); err != nil {
		return fmt.Errorf("register service %q: %w", name, err)
	}

	printRCInstalled(svc, absDir)

	return nil
}

func printRCInstalled(svc rcService, absDir string) {
	_, _ = fmt.Fprintf(os.Stdout, "Service %q installed (rc.d script, starts at boot as user %s).\n",
		svc.name, systemdServiceUser)
	_, _ = fmt.Fprintf(os.Stdout, "Script:        %s\n", svc.scriptPath)
	_, _ = fmt.Fprintf(os.Stdout, "Configuration (YAML): %s\n", filepath.Join(absDir, "config.yml"))
	_, _ = fmt.Fprintf(os.Stdout, "Configuration (ENV):  %s\n", filepath.Join(absDir, "config.env"))
	_, _ = fmt.Fprintf(os.Stdout, "Logs:          %s\n", filepath.Join(absDir, serviceLogDir))
	_, _ = fmt.Fprintf(os.Stdout, "ICMP checks need root: sysrc %s_runas=root\n", svc.name)
	_, _ = fmt.Fprintln(os.Stdout, "Start it with: solidping service start")
}

// ensureServiceUser returns the uid of systemdServiceUser, creating it with
// pw(8) when it does not exist: no login, no home created, its own group.
func ensureServiceUser(ctx context.Context, absDir string) (int, error) {
	account, err := lookupUser(systemdServiceUser)
	if errors.As(err, new(user.UnknownUserError)) {
		out, addErr := runCommand(ctx, "pw", "useradd", "-n", systemdServiceUser,
			"-c", "SolidPing", "-d", absDir, "-s", "/usr/sbin/nologin")
		if addErr != nil {
			return 0, fmt.Errorf("create user %s: %w: %s", systemdServiceUser, addErr, strings.TrimSpace(string(out)))
		}

		_, _ = fmt.Fprintf(os.Stdout, "Created system user %q.\n", systemdServiceUser)
		account, err = lookupUser(systemdServiceUser)
	}

	if err != nil {
		return 0, fmt.Errorf("look up user %s: %w", systemdServiceUser, err)
	}

	uid, err := strconv.Atoi(account.Uid)
	if err != nil {
		return 0, fmt.Errorf("uid of %s: %w", systemdServiceUser, err)
	}

	return uid, nil
}

func serviceUninstall(ctx context.Context, name string) error {
	if geteuid() != 0 {
		return errRCNeedsRoot
	}

	svc, err := newRCService(name)
	if err != nil {
		return err
	}

	if err = svc.installed(); err != nil {
		return err
	}

	// onestatus fails when it is not running: nothing to stop then.
	if svc.service(ctx, "onestatus") == nil {
		if err = svc.service(ctx, "onestop"); err != nil {
			return fmt.Errorf("stop service %q: %w", name, err)
		}
	}

	if err = os.Remove(svc.scriptPath); err != nil {
		return fmt.Errorf("remove %s: %w", svc.scriptPath, err)
	}

	if err = svc.run(ctx, "sysrc", "-x", name+"_enable"); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
	}

	_, _ = fmt.Fprintf(os.Stdout, "Service %q removed. The data folder is kept.\n", name)

	return nil
}

func serviceStart(ctx context.Context, name string) error {
	svc, err := newRCService(name)
	if err != nil {
		return err
	}

	if err = svc.installed(); err != nil {
		return err
	}

	if err = svc.service(ctx, "start"); err != nil {
		return fmt.Errorf("start service %q: %w", name, err)
	}

	_, _ = fmt.Fprintf(os.Stdout, "Service %q started.\n", name)

	return nil
}

// serviceStop sends SIGTERM through daemon(8) and waits until the server has
// stopped (rc.subr waits for the pid). It stays enabled, so it starts again at
// the next boot.
func serviceStop(ctx context.Context, name string) error {
	svc, err := newRCService(name)
	if err != nil {
		return err
	}

	if err = svc.installed(); err != nil {
		return err
	}

	if err = svc.service(ctx, "stop"); err != nil {
		return fmt.Errorf("stop service %q: %w", name, err)
	}

	_, _ = fmt.Fprintf(os.Stdout, "Service %q stopped.\n", name)

	return nil
}

// serviceRun is what daemon(8) launches. It enters the data folder, so
// config.yml and the SQLite database resolve there, logs to logs/ in it, and
// runs `serve`, which stops gracefully on the SIGTERM daemon forwards. A failed
// run exits non-zero and daemon restarts it.
func serviceRun(ctx context.Context, _, dir, _ string) error {
	// What install checked may have changed since.
	if err := checkServiceRunPaths(dir); err != nil {
		return err
	}

	logOut, err := enterServiceDir(dir)
	if err != nil {
		return err
	}

	return serveTo(ctx, logOut)
}
