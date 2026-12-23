package sshconsole

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/annetutil/gnetcli/pkg/credentials"
	"github.com/annetutil/gnetcli/pkg/streamer"
	"github.com/annetutil/gnetcli/pkg/streamer/ssh"
)

func newTestStreamer() *Streamer {
	serverCreds := credentials.NewSimpleCredentials(credentials.WithUsername("console-user"))
	deviceCreds := credentials.NewSimpleCredentials(credentials.WithUsername("root"))
	return NewStreamer("192.0.2.10", serverCreds, deviceCreds, []ssh.StreamerOption{ssh.WithPort(3015)})
}

func TestFeatures(t *testing.T) {
	s := newTestStreamer()
	require.False(t, s.HasFeature(streamer.AutoLogin), "SSH login reaches the console server only")
	require.False(t, s.HasFeature(streamer.Cmd), "exec would run on the console server")
}

func TestCredentials(t *testing.T) {
	s := newTestStreamer()
	login, err := s.GetCredentials().GetUsername()
	require.NoError(t, err)
	require.Equal(t, "root", login, "genericcli answers the device prompt with the device credentials")
	sshLogin, err := s.Streamer.GetCredentials().GetUsername()
	require.NoError(t, err)
	require.Equal(t, "console-user", sshLogin, "SSH authenticates to the console server")
}

func TestRefusesConsoleServerOperations(t *testing.T) {
	s := newTestStreamer()
	_, err := s.Cmd(context.Background(), "show version")
	require.Error(t, err)
	_, err = s.Download([]string{"/var/tmp/x"}, false)
	require.ErrorIs(t, err, errNoFileTransfer)
	require.ErrorIs(t, s.Upload(map[string]streamer.File{}), errNoFileTransfer)
}

func TestWakeup(t *testing.T) {
	require.Equal(t, []byte("\r"), newTestStreamer().wakeup)
	s := NewStreamer("192.0.2.10", nil, nil, nil, WithWakeup(nil))
	require.Empty(t, s.wakeup)
}
