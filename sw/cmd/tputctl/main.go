// Lệnh tputctl là CLI của máy đo RFC 2544, client của REST API + WebSocket (`06` §6.1).
//
// Trên thiết bị: nối socket Unix của tputd (chỉ root, không cần đăng nhập). Từ PC: --addr https://<máy> --token <token>.
// Mọi lệnh có --output json.
package main

import (
	"context"
	"io"
	"os"
	"os/signal"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// Run chạy CLI với args, trả mã thoát (0 = thành công, 1 = lỗi, 2 = sai cú pháp, 3 = bài đo không completed).
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	a := &app{stdin: stdin, out: stdout, errw: stderr}
	return a.run(ctx, args)
}
