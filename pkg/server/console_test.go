package server

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/annetutil/gnetcli/pkg/device"
	pb "github.com/annetutil/gnetcli/pkg/server/proto"
	"github.com/annetutil/gnetcli/pkg/streamer"
	"github.com/annetutil/gnetcli/pkg/streamer/sshconsole"
)

func newConsoleTestServer(sshConfig map[string]map[string]string, deviceMaps map[string]func(streamer.Connector) device.Device) *Server {
	logger := zap.NewNop()
	return &Server{
		log:        logger,
		deviceMaps: deviceMaps,
		hostParams: map[string]hostParams{},
		devAuthApp: authApp{
			config:    authAppConfig{Login: "console-admin", SshConfig: true},
			log:       logger,
			sshConfig: mockSSHConfigReader{configs: sshConfig},
		},
	}
}

func consoleParams() *pb.HostParams {
	return &pb.HostParams{
		Host:         "sw1",
		Device:       "juniper",
		Ip:           "192.0.2.10",
		Port:         3015,
		StreamerType: pb.StreamerType_StreamerType_ssh_console,
		Credentials:  &pb.Credentials{Login: "root"},
	}
}

func username(t *testing.T, c interface{ GetUsername() (string, error) }) string {
	t.Helper()
	u, err := c.GetUsername()
	require.NoError(t, err)
	return u
}

func TestConsoleHostParams(t *testing.T) {
	s := newConsoleTestServer(map[string]map[string]string{
		// The device's own entry must not redirect a console connection.
		"sw1":        {"Hostname": "192.0.2.10"},
		"192.0.2.10": {"ProxyJump": "jump.example"},
	}, nil)

	res, err := s.getHostParams("sw1", consoleParams())
	require.NoError(t, err)
	require.Equal(t, pb.StreamerType_StreamerType_ssh_console, res.streamerType)
	require.Equal(t, netip.MustParseAddr("192.0.2.10"), res.ip)
	require.Equal(t, 3015, res.port)
	require.Equal(t, "jump.example", res.proxyJump, "ssh config is looked up by the console address")
	require.Empty(t, res.environment, "no SetEnv on a console server session")
	require.Equal(t, "console-admin", username(t, res.creds), "SSH uses the server's dev_auth")
	require.Equal(t, "root", username(t, res.deviceCreds), "the device login uses the request credentials")
	require.Empty(t, res.deviceCreds.GetPasswords(context.Background()), "factory root has no password")

	host, port := s.makeConnectArg("sw1", res)
	require.Equal(t, "192.0.2.10", host)
	require.Equal(t, 3015, port)
}

func TestConsoleHostParamsRefused(t *testing.T) {
	s := newConsoleTestServer(nil, nil)
	cases := map[string]struct {
		edit func(*pb.HostParams)
		err  error
	}{
		"no credentials": {func(p *pb.HostParams) { p.Credentials = nil }, errConsoleNoDeviceCreds},
		"empty login":    {func(p *pb.HostParams) { p.Credentials = &pb.Credentials{Password: "x"} }, errConsoleNoDeviceCreds},
		"no address":     {func(p *pb.HostParams) { p.Ip = "" }, errConsoleNoAddress},
		"no port":        {func(p *pb.HostParams) { p.Port = 0 }, errConsoleNoPort},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := consoleParams()
			tc.edit(p)
			_, err := s.getHostParams("sw1", p)
			require.ErrorIs(t, err, tc.err)
		})
	}
}

func TestConsoleMakeDevice(t *testing.T) {
	var got streamer.Connector
	s := newConsoleTestServer(nil, map[string]func(streamer.Connector) device.Device{
		"juniper": func(c streamer.Connector) device.Device {
			got = c
			return &fileTransferTestDevice{}
		},
	})
	params, err := s.getHostParams("sw1", consoleParams())
	require.NoError(t, err)
	_, err = s.makeDevice("sw1", params, nil, zap.NewNop())
	require.NoError(t, err)

	console, ok := got.(*sshconsole.Streamer)
	require.True(t, ok, "ssh_console builds an sshconsole connector, got %T", got)
	require.Equal(t, "root", username(t, console.GetCredentials()))
	require.Equal(t, "console-admin", username(t, console.Streamer.GetCredentials()))
}

func TestConsoleMakeDeviceWithoutDeviceCreds(t *testing.T) {
	// ssh_console stored by SetupHostParams carries no request credentials.
	s := newConsoleTestServer(nil, map[string]func(streamer.Connector) device.Device{
		"juniper": func(streamer.Connector) device.Device { return &fileTransferTestDevice{} },
	})
	params := hostParams{device: "juniper", streamerType: pb.StreamerType_StreamerType_ssh_console, ip: netip.MustParseAddr("192.0.2.10"), port: 3015}
	params.creds, _ = s.devAuthApp.Get("192.0.2.10")
	_, err := s.makeDevice("sw1", params, nil, zap.NewNop())
	require.ErrorIs(t, err, errConsoleNoDeviceCreds)
}
