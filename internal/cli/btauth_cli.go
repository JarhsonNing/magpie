package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/btauth"
)

func loginCmd(args []string) error {
	var username, password string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-u" || a == "--username":
			if i+1 >= len(args) {
				return fmt.Errorf("%s 需要指定账号", a)
			}
			i++
			username = args[i]
		case strings.HasPrefix(a, "--username="):
			username = strings.TrimPrefix(a, "--username=")
		case a == "-p" || a == "--password":
			if i+1 >= len(args) {
				return fmt.Errorf("%s 需要指定密码", a)
			}
			i++
			password = args[i]
		case strings.HasPrefix(a, "--password="):
			password = strings.TrimPrefix(a, "--password=")
		default:
			if username == "" && !strings.HasPrefix(a, "-") {
				username = a
			} else {
				return fmt.Errorf("未知参数 %q（用法：login [--username <账号>]）", a)
			}
		}
	}

	in := bufio.NewReader(os.Stdin)
	if strings.TrimSpace(username) == "" {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return fmt.Errorf("非交互式终端请通过 --username 与 --password 提供登录凭据")
		}
		fmt.Printf("BitTunnel 账号 (%s): ", btauth.BaseURL())
		line, err := in.ReadString('\n')
		if err != nil {
			return err
		}
		username = strings.TrimSpace(line)
	}
	if password == "" {
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Print("密码: ")
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err != nil {
				return err
			}
			password = string(b)
		} else {
			line, err := in.ReadString('\n')
			if err != nil {
				return err
			}
			password = strings.TrimRight(line, "\r\n")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sess, err := btauth.SignIn(ctx, username, password)
	if err != nil {
		return err
	}
	// Fetch models synchronously in CLI so `models` works immediately after `login`.
	btauth.RefreshModelsAsync()
	agent.SyncCatalogSoon()
	fmt.Println(green.Render("✓"), "已登录", bold.Render(sess.Username), muted.Render("· "+sess.BaseURL+" · 已配置 BitTunnel 供应商与 BitTunnel 令牌"))
	return nil
}

func logoutCmd(_ []string) error {
	if err := btauth.SignOut(); err != nil {
		return err
	}
	agent.SyncCatalogSoon()
	fmt.Println(green.Render("✓"), "已退出 BitTunnel 登录，并清理本地 API Key")
	return nil
}

func whoamiCmd(_ []string) error {
	st := btauth.CurrentState()
	if st.FileError != "" {
		return fmt.Errorf("%s", st.FileError)
	}
	if !st.SignedIn {
		fmt.Println(muted.Render("未登录 · 请运行 login 或打开 BitTunnel 桌面端登录 (" + st.BaseURL + ")"))
		return nil
	}
	name := st.Username
	if st.DisplayName != "" && st.DisplayName != st.Username {
		name += " (" + st.DisplayName + ")"
	}
	fmt.Println(green.Render("✓"), bold.Render(name), muted.Render("· "+st.BaseURL))
	return nil
}

// cliBypassesAuthGate lists commands that either open the GUI/web login screen
// themselves or manage sign-in / diagnostics without exposing model forwarding.
func cliBypassesAuthGate(args []string) bool {
	if len(args) == 0 {
		return hasGUI // GUI opens its own full-screen login gate; nogui falls through to TUI
	}
	if strings.HasPrefix(strings.ToLower(args[0]), "bittunnel:") {
		return hasGUI
	}
	switch args[0] {
	case "login", "logout", "whoami",
		"app", "gui", "tray", "panel", "web", "-Embedding",
		"serve", "daemon", "autostart", "uninstall", "status", "log", "logs", "licenses", "version", "-v", "--version", "-h", "--help", "help":
		return true
	}
	return false
}
