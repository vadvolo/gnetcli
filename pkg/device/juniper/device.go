/*
Package juniper implements juniper CLI using genericcli.
*/
package juniper

import (
	"fmt"
	"regexp"
	"time"

	"github.com/annetutil/gnetcli/pkg/cmd"
	"github.com/annetutil/gnetcli/pkg/device/genericcli"
	"github.com/annetutil/gnetcli/pkg/expr"
	"github.com/annetutil/gnetcli/pkg/streamer"
)

const (
	promptExpression        = `(\r\n({master}\[edit\]|{master}|{master:\d}|\[edit\]))?(\r\n|^)(?P<prompt>([\w\-.]+@[\w\-.]+|root)[>#]) ` + consoleTail + `$`
	errorExpression         = `(\n|^)(syntax error\.|syntax error, expecting <command>.|unknown command\.|error: (configuration check-out failed|configuration database modified|commit failed: \([\w ]+\))|configure exclusive error: .+)\r\n`
	pagerExpression         = `\n---\(more( \d+%)?\)---$`
	consoleTail             = `(?: *\r\r\n(?:[^\r\n]*\r\r\n)*)?`
	promptWindow            = 4096
	consolePasswordDelay    = 1500 * time.Millisecond
	loginExpression         = `(\r\n|^)([\w\-.]+ )?login: ?$`
	passwordExpression      = `(\r\n|^)Password: ?$`
	passwordErrorExpression = `(\r\n|^)Login incorrect\r\n`
	shellExpression         = `(\r\n|^)root@[\w\-.]*(:RE:\d+)?% `
)

var autoCommands = []cmd.Cmd{
	cmd.NewCmd("set cli complete-on-space off"),
	cmd.NewCmd("set cli screen-length 0"),
	cmd.NewCmd("set cli screen-width 1024"),
	cmd.NewCmd("set cli terminal ansi"),
}

func NewDevice(connector streamer.Connector, opts ...genericcli.GenericDeviceOption) genericcli.GenericDevice {
	cli := genericcli.MakeGenericCLI(
		expr.NewSimpleExprLast(promptWindow).FromPattern(promptExpression),
		expr.NewSimpleExprLast200().FromPattern(errorExpression),
		genericcli.WithPager(
			expr.NewSimpleExprLast200().FromPattern(pagerExpression),
		),
		genericcli.WithLoginExprs(
			expr.NewSimpleExprLast200().FromPattern(loginExpression),
			expr.NewSimpleExprLast200().FromPattern(passwordExpression),
			expr.NewSimpleExprLast200().FromPattern(passwordErrorExpression),
		),
		// Only the device's own login (console, telnet) types a password here.
		genericcli.WithPasswordDelay(consolePasswordDelay),
		genericcli.WithLoginCallbacks([]cmd.ExprCallback{
			cmd.NewExprCallback("/"+shellExpression+"/", "cli\n"),
		}),
		genericcli.WithAutoCommands(autoCommands),
		genericcli.WithSFTPEnabled(),
		genericcli.WithEchoExprFn(func(c cmd.Cmd) expr.Expr {
			return expr.NewSimpleExpr().FromPattern(fmt.Sprintf(`%s *\r\n`, regexp.QuoteMeta(string(c.Value()))))
		}),
		genericcli.WithTerminalParams(400, 0),
	)
	return genericcli.MakeGenericDevice(cli, connector, opts...)
}
