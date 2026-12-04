package apitest

import (
	"io"
	"log"
	"path/filepath"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/auth"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/events"
	"github.com/luantc97/fpga_rfc2544/sw/internal/configstore"
)

// Env gom một server API dựng trên engine/thiết bị giả.
type Env struct {
	Server        *api.Server
	Engine        *Engine
	Device        *Device
	Hub           *events.Hub
	Users         *auth.Store
	Sessions      *auth.Sessions
	Limiter       *auth.Limiter
	Configs       *configstore.Store
	AdminPassword string // mật khẩu ban đầu của admin (bắt đổi)
}

// Options chỉnh Env.
type Options struct {
	Debug          bool
	InsecureCookie bool
	TLS            *api.TLSManager
	Audit          auth.Auditor
	BcryptCost     int // 0 = bcrypt.MinCost-ish nhanh cho test (vẫn ≥ 10 theo auth)
}

// NewEnv dựng server với dữ liệu lưu trong dir.
func NewEnv(dir string, o Options) (*Env, error) {
	hub := events.NewHub(0)
	eng := NewEngine(hub)
	dev := NewDevice(eng, hub)
	users, pw, err := auth.Open(filepath.Join(dir, "users.json"), o.BcryptCost)
	if err != nil {
		return nil, err
	}
	cs, err := configstore.Open(filepath.Join(dir, "configs"), configstore.CreatedBy{Variant: "10g", SWVersion: "0.0.0-fake"},
		api.ConfigValidator(eng))
	if err != nil {
		return nil, err
	}
	sess := auth.NewSessions(0)
	lim := auth.NewLimiter()
	srv, err := api.New(api.Config{Engine: eng, Device: dev, Network: dev, Configs: cs, Hub: hub, Users: users, Sessions: sess,
		Limiter: lim, Audit: o.Audit, TLS: o.TLS, Debug: o.Debug, InsecureCookie: o.InsecureCookie,
		Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		return nil, err
	}
	return &Env{Server: srv, Engine: eng, Device: dev, Hub: hub, Users: users, Sessions: sess, Limiter: lim, Configs: cs,
		AdminPassword: pw}, nil
}
