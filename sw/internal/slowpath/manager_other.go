//go:build !linux

package slowpath

import "errors"

// ManagerOptions (chỉ Linux có slow path thật).
type ManagerOptions struct {
	IO         map[int]FrameIO
	NetnsDir   string
	NamePrefix string
}

// NewManager báo lỗi ngoài Linux.
func NewManager(ManagerOptions) (Service, error) {
	return nil, errors.New("slowpath: chỉ chạy trên Linux")
}
