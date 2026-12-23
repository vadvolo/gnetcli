package juniper

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/annetutil/gnetcli/pkg/cmd"
	"github.com/annetutil/gnetcli/pkg/credentials"
	"github.com/annetutil/gnetcli/pkg/streamer/ssh"
	"github.com/annetutil/gnetcli/pkg/streamer/sshconsole"
	"github.com/annetutil/gnetcli/pkg/testutils"
	m "github.com/annetutil/gnetcli/pkg/testutils/mock"
)

// What a factory-default EX4100 prints on its serial console: the shell prompt
// is followed by Auto Image Upgrade (ZTP) syslog lines before it is read.
const ztpSpam = "" +
	"root@:RE:0%                                                                                \r\r\n" +
	"Auto Image Upgrade: Phone-home ZTP failed, reset all enabled DHCP clients                  \r\r\n" +
	"                                                                               \r\r\n" +
	"Auto Image Upgrade: DHCP INET Client State Reset : irb.0 vme.0                             \r\r\n"

func TestConsolePrompt(t *testing.T) {
	testutils.ExprTester(t, [][]byte{
		[]byte("\r\nroot> "),
		[]byte("\r\n{master:0}\r\nroot> "),
		[]byte("\r\n{master:0}[edit]\r\nroot# "),
		[]byte("\r\nuser@host> "),
		// Console lines after the prompt, as the factory-default EX4100 printed them.
		[]byte("\r\n{master:0}[edit]\r\nroot#                                        \r\r\n" +
			"\"delete chassis auto-image-upgrade\"  and commit                                  \r\r\n"),
		[]byte("\r\nroot> " + ztpSpam[len("root@:RE:0%"):]),
	}, promptExpression)
	testutils.ExprTesterFalse(t, [][]byte{
		[]byte("\r\nsome text> "),
		[]byte("\r\nxroot> "),
		[]byte("\r\nroot>"),
		[]byte("\r\nroot@:RE:0% "),
		// Ordinary output after a prompt-looking line is not a prompt.
		[]byte("\r\nroot> \r\nsome output\r\n"),
		[]byte("\r\nroot# show version\r\nModel: ex4100-48p\r\n"),
	}, promptExpression)
}

func TestConsoleLogin(t *testing.T) {
	testutils.ExprTester(t, [][]byte{
		[]byte("\r\nFreeBSD/arm64 (Amnesiac) (ttyu0)\r\n\r\nlogin: "),
		[]byte("\r\nsw1 login: "),
		[]byte("login:"),
	}, loginExpression)
	testutils.ExprTesterFalse(t, [][]byte{
		[]byte("\r\nLast login: Sat Aug 15 00:13:12 on ttyu0\r\n"),
		[]byte("\r\nroot> "),
	}, loginExpression)
	testutils.ExprTester(t, [][]byte{
		[]byte("\r\nPassword:"),
		[]byte("root\r\nPassword: "),
	}, passwordExpression)
	testutils.ExprTester(t, [][]byte{
		[]byte("\r\nLogin incorrect\r\n"),
	}, passwordErrorExpression)
}

func TestConsoleShell(t *testing.T) {
	testutils.ExprTester(t, [][]byte{
		[]byte("\r\nroot@:RE:0% "),
		[]byte("\r\nroot@sw1:RE:0% "),
		[]byte("\r\n" + ztpSpam),
	}, shellExpression)
	testutils.ExprTesterFalse(t, [][]byte{
		[]byte("\r\nroot> "),
		[]byte("\r\nuser@host:~% "),
	}, shellExpression)
}

func consoleAutoCommands(prompt string) []m.Action {
	var res []m.Action
	for _, c := range autoCommands {
		res = append(res,
			m.Expect(string(c.Value())+"\n"),
			m.SendEcho(string(c.Value())+" \r\n"),
			m.Send("\r\n"+prompt),
		)
	}
	return res
}

// TestConsoleDialog runs the whole console login through sshconsole: the
// wakeup newline, the device's login prompt answered with the device
// credentials, the root shell (with ZTP lines after its prompt) left with
// "cli", then the CLI.
func TestConsoleDialog(t *testing.T) {
	const prompt = "{master:0}\r\nroot> "
	dialog := m.ConcatMultipleSlices([][]m.Action{
		{
			m.Expect("\r"),
			m.Send("\r\nFreeBSD/arm64 (Amnesiac) (ttyu0)\r\n\r\nlogin: "),
			m.Expect("root\n"),
			m.Send("root\r\nLast login: Sat Aug 15 00:13:12 on ttyu0\r\n\r\n"),
			m.Send("--- JUNOS 23.4R2-S4.11 Kernel 64-bit  JNPR-12.1-20241031.89001bf_buil\r\n"),
			m.Send(ztpSpam),
			m.Expect("cli\n"),
			m.Send("cli\r\n" + prompt),
		},
		consoleAutoCommands(prompt),
		{
			m.Expect("show version\n"),
			m.SendEcho("show version \r\n"),
			m.Send("Model: ex4100-48p\r\nJunos: 23.4R2-S4.11\r\n"),
			m.Send("\r\n" + prompt),
			m.Close(),
		},
	})

	logger := zap.NewNop()
	server, err := m.NewMockSSHServer(dialog, m.WithLogger(logger))
	require.NoError(t, err)
	g := new(errgroup.Group)
	g.Go(func() error { return server.Run(context.Background()) })
	host, port := server.GetAddress()

	serverCreds := credentials.NewSimpleCredentials(credentials.WithUsername("console-user"))
	deviceCreds := credentials.NewSimpleCredentials(credentials.WithUsername("root"))
	connector := sshconsole.NewStreamer(host, serverCreds, deviceCreds,
		[]ssh.StreamerOption{ssh.WithPort(port), ssh.WithLogger(logger)})
	dev := NewDevice(connector)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, dev.Connect(ctx))
	res, err := dev.ExecuteCtx(ctx, cmd.NewCmd("show version"))
	require.NoError(t, err)
	require.Equal(t, "Model: ex4100-48p\nJunos: 23.4R2-S4.11\n", string(res.Output()))
	dev.Close()
	require.NoError(t, g.Wait())
}
