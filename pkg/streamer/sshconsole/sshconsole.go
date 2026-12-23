/*
Package sshconsole reaches a device's serial console through a console
server that exposes each serial port over SSH (Opengear: port 3000+N, or
"user:portN" on port 22).

SSH authenticates to the console server with its own credentials. What comes
out of the session is the raw serial line, so the device's own login prompt
still has to be answered: the connector reports no AutoLogin, which makes
genericcli run its login procedure with the device credentials returned by
GetCredentials. A serial line prints nothing until it receives input, so a
newline is written right after the session opens.
*/
package sshconsole

import (
	"context"
	"errors"
	"fmt"

	"github.com/annetutil/gnetcli/pkg/cmd"
	"github.com/annetutil/gnetcli/pkg/credentials"
	"github.com/annetutil/gnetcli/pkg/streamer"
	"github.com/annetutil/gnetcli/pkg/streamer/ssh"
)

const defaultWakeup = "\r"

type Streamer struct {
	*ssh.Streamer
	deviceCredentials credentials.Credentials
	wakeup            []byte
}

var _ streamer.Connector = (*Streamer)(nil)

type Option func(*Streamer)

// WithWakeup sets what is written once the session opens. Empty disables it.
func WithWakeup(wakeup []byte) Option {
	return func(s *Streamer) {
		s.wakeup = wakeup
	}
}

// NewStreamer connects to host with serverCredentials over SSH (sshOpts, e.g.
// ssh.WithPort(3015)) and logs in to the device with deviceCredentials.
func NewStreamer(host string, serverCredentials, deviceCredentials credentials.Credentials, sshOpts []ssh.StreamerOption, opts ...Option) *Streamer {
	s := &Streamer{
		Streamer:          ssh.NewStreamer(host, serverCredentials, sshOpts...),
		deviceCredentials: deviceCredentials,
		wakeup:            []byte(defaultWakeup),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Streamer) Init(ctx context.Context) error {
	if err := s.Streamer.Init(ctx); err != nil {
		return err
	}
	if len(s.wakeup) == 0 {
		return nil
	}
	if err := s.Streamer.Write(s.wakeup); err != nil {
		return fmt.Errorf("console wakeup: %w", err)
	}
	return nil
}

// GetCredentials returns the device credentials: genericcli uses them to
// answer the device's login prompt. The console server credentials are only
// used by the SSH layer.
func (s *Streamer) GetCredentials() credentials.Credentials {
	return s.deviceCredentials
}

// HasFeature reports neither AutoLogin nor Cmd: SSH only reaches the console
// server, so both would act on it rather than on the device.
func (s *Streamer) HasFeature(feature streamer.Const) bool {
	if feature == streamer.AutoLogin || feature == streamer.Cmd {
		return false
	}
	return s.Streamer.HasFeature(feature)
}

// Cmd would run the command on the console server, not on the device.
func (s *Streamer) Cmd(context.Context, string) (cmd.CmdRes, error) {
	return nil, fmt.Errorf("sshconsole does not support Cmd")
}

// errNoFileTransfer: SFTP would open on the console server, not on the device.
var errNoFileTransfer = errors.New("sshconsole does not support file transfer: SFTP would reach the console server")

// EnableSFTP is a no-op: genericcli enables SFTP for devices that support it,
// but over a console the SFTP subsystem belongs to the console server.
func (s *Streamer) EnableSFTP() {}

func (s *Streamer) Download([]string, bool) (map[string]streamer.File, error) {
	return nil, errNoFileTransfer
}

func (s *Streamer) Upload(map[string]streamer.File) error {
	return errNoFileTransfer
}
