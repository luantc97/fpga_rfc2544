//go:build tools

// Package deps ghim các thư viện ngoài được ADR-011 cho phép, để `go mod vendor` giữ chúng
// trước khi mã dùng tới. Không build vào sản phẩm (build tag `tools`).
package deps

import (
	_ "github.com/vishvananda/netlink"
	_ "github.com/vishvananda/netns"
	_ "golang.org/x/crypto/bcrypt"
	_ "golang.org/x/sys/unix"
)
