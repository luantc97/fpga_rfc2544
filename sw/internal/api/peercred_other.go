//go:build !linux

package api

import (
	"net"
	"os"
)

// Ngoài Linux (chỉ để phát triển trên PC): tin quyền 0600 của file socket.
func peerUID(c net.Conn) (int, error) { return os.Getuid(), nil }
