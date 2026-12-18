package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// ConsoleSession is a stream of host console lines.
type ConsoleSession interface {
	Run(ctx context.Context, onLine func(string)) error
}

var (
	errVSPAuth    = errors.New("iLO SSH authentication failed")
	errVSPHostKey = errors.New("iLO SSH host key verification failed")
)

// VSPSession streams the host serial console through the iLO SSH CLI VSP command.
// It avoids the IPMI/SOL dependency and works with an iLO Operator account.
type VSPSession struct {
	Host       *Host
	Secret     *Secret
	Redactor   *Redactor
	Logger     *slog.Logger
	Port       int
	KnownHosts string
}

func newConsoleSession(cfg *Config, h *Host, sec *Secret, redactor *Redactor, logger *slog.Logger) ConsoleSession {
	switch strings.ToLower(strings.TrimSpace(cfg.ConsoleBackend)) {
	case "ilo-vsp", "vsp", "hpe-vsp", "ssh-vsp":
		port := cfg.VSPPort
		if port == 0 {
			port = 22
		}
		return &VSPSession{
			Host: h, Secret: sec, Redactor: redactor, Logger: logger,
			Port: port, KnownHosts: cfg.SSHKnownHosts,
		}
	default:
		return &SOLSession{Host: h, Secret: sec, Redactor: redactor, Logger: logger}
	}
}

func (s *VSPSession) Run(ctx context.Context, onLine func(string)) error {
	if !s.Host.SOLEnabled {
		s.Logger.Info("console disabled for this host")
		return nil
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		err := s.runOnce(ctx, onLine)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, errVSPAuth) || errors.Is(err, errVSPHostKey) {
			return err
		}
		if err != nil {
			s.Logger.Warn("iLO VSP stream ended; reconnecting in 5s", "error", s.Redactor.Redact(err.Error()))
		}
		select {
		case <-time.After(5 * time.Second):
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *VSPSession) runOnce(ctx context.Context, onLine func(string)) error {
	host := bmcHostFromEndpoint(s.Host.Endpoint())
	addr := net.JoinHostPort(host, strconv.Itoa(s.Port))

	knownHosts := strings.TrimSpace(s.KnownHosts)
	if knownHosts == "" {
		if home, err := os.UserHomeDir(); err == nil {
			knownHosts = filepath.Join(home, ".ssh", "known_hosts")
		}
	}
	hostKeyCallback := ssh.InsecureIgnoreHostKey()
	if knownHosts != "" {
		cb, err := knownhosts.New(knownHosts)
		if err != nil {
			return fmt.Errorf("load SSH known_hosts %s: %w", knownHosts, err)
		}
		hostKeyCallback = cb
	} else {
		s.Logger.Warn("iLO SSH host key verification disabled; no known_hosts file")
	}

	cfg := &ssh.ClientConfig{
		User: s.Secret.Username,
		Auth: []ssh.AuthMethod{
			ssh.Password(s.Secret.Password),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = s.Secret.Password
				}
				return answers, nil
			}),
		},
		HostKeyCallback: hostKeyCallback,
		Timeout:         10 * time.Second,
	}

	client, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		msg := s.Redactor.Redact(err.Error())
		var keyErr *knownhosts.KeyError
		if errors.As(err, &keyErr) || strings.Contains(strings.ToLower(msg), "knownhosts") || strings.Contains(strings.ToLower(msg), "host key") {
			return fmt.Errorf("%w: %s", errVSPHostKey, msg)
		}
		if strings.Contains(strings.ToLower(msg), "unable to authenticate") {
			return fmt.Errorf("%w: %s", errVSPAuth, msg)
		}
		return fmt.Errorf("connect iLO SSH %s: %s", addr, msg)
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("open iLO SSH session: %s", s.Redactor.Redact(err.Error()))
	}
	defer session.Close()
	session.Stderr = io.Discard

	if err := session.RequestPty("vt100", 40, 160, ssh.TerminalModes{}); err != nil {
		return fmt.Errorf("request iLO SSH pty: %s", s.Redactor.Redact(err.Error()))
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		return fmt.Errorf("iLO SSH stdin: %s", s.Redactor.Redact(err.Error()))
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		return fmt.Errorf("iLO SSH stdout: %s", s.Redactor.Redact(err.Error()))
	}
	if err := session.Shell(); err != nil {
		return fmt.Errorf("start iLO SSH shell: %s", s.Redactor.Redact(err.Error()))
	}
	if _, err := io.WriteString(stdin, "vsp\r"); err != nil {
		return fmt.Errorf("start iLO VSP: %s", s.Redactor.Redact(err.Error()))
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = session.Close()
			_ = client.Close()
		case <-done:
		}
	}()

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if isVSPBanner(line) {
			continue
		}
		onLine(line)
	}
	scanErr := sc.Err()
	waitErr := session.Wait()

	if ctx.Err() != nil {
		return nil
	}
	if scanErr != nil {
		return fmt.Errorf("read iLO VSP: %s", s.Redactor.Redact(scanErr.Error()))
	}
	if waitErr != nil {
		return fmt.Errorf("iLO VSP session closed: %s", s.Redactor.Redact(waitErr.Error()))
	}
	return nil
}

func isVSPBanner(line string) bool {
	t := strings.TrimSpace(line)
	switch {
	case strings.Contains(t, "</>hpeiLO->"):
		return true
	case t == "vsp":
		return true
	case strings.HasPrefix(t, "Integrated Lights-Out"):
		return true
	case t == "Starting virtual serial port":
		return true
	case strings.HasPrefix(t, "Press 'ESC (' to return to the CLI Session"):
		return true
	case strings.HasPrefix(t, "Virtual Serial Port Active:"):
		return true
	}
	return false
}

func validConsoleBackend(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "ipmi", "sol", "ilo-vsp", "vsp", "hpe-vsp", "ssh-vsp":
		return true
	}
	return false
}
