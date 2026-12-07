package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/engine"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// EngineAdapter nối engine.Service (A6) vào api.Engine (A7). Chỉ đổi kiểu và lỗi, không có logic riêng.
type EngineAdapter struct {
	S *engine.Service
}

var _ api.Engine = EngineAdapter{}

// engineErr đổi lỗi của engine sang lỗi chuẩn của API.
func engineErr(err error) error {
	if err == nil {
		return nil
	}
	var ce result.ConfigErrors
	switch {
	case errors.As(err, &ce):
		return &api.ValidationError{Fields: fieldErrors(ce)}
	case errors.Is(err, engine.ErrBusy):
		return fmt.Errorf("%w: %v", api.ErrBusy, err)
	case errors.Is(err, engine.ErrNotFound):
		return fmt.Errorf("%w: %v", api.ErrNotFound, err)
	case errors.Is(err, engine.ErrLinkDown):
		return fmt.Errorf("%w: %v", api.ErrLinkDown, err)
	case errors.Is(err, engine.ErrHW):
		return fmt.Errorf("%w: %v", api.ErrHW, err)
	}
	return err
}

func fieldErrors(in []result.FieldError) []api.FieldError {
	out := make([]api.FieldError, len(in))
	for i, f := range in {
		out[i] = api.FieldError{Path: jsonPointer(f.Path), Message: f.Message}
	}
	return out
}

// jsonPointer đổi đường dẫn trường của engine ("rate.start", "ip_sizes[2]", "reset.reset_types[0]") sang JSON
// Pointer RFC 6901 mà C4 quy định ("/rate/start", "/ip_sizes/2"). Đường dẫn rỗng (cả cấu hình) và đường dẫn đã là
// JSON Pointer giữ nguyên.
func jsonPointer(p string) string {
	if p == "" || strings.HasPrefix(p, "/") {
		return p
	}
	p = strings.ReplaceAll(p, "]", "")
	p = strings.ReplaceAll(p, "[", ".")
	parts := strings.Split(p, ".")
	for i, s := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
	}
	return "/" + strings.Join(parts, "/")
}

func testInfo(e result.Entry) api.TestInfo {
	return api.TestInfo{ID: e.ID, Name: e.Name, Mode: e.Mode, Status: e.Status, StartedAt: e.StartedAt,
		FinishedAt: e.FinishedAt, EstimateS: e.EstimateS}
}

func (a EngineAdapter) Validate(ctx context.Context, cfg json.RawMessage, mode api.ValidateMode) (api.Validation, error) {
	v := a.S.Validate(cfg, mode == api.ValidateFull)
	return api.Validation{Valid: v.Valid, Errors: fieldErrors(v.Errors), Warnings: append([]string{}, v.Warnings...),
		EstimateS: v.EstimateS}, nil
}

func (a EngineAdapter) Start(ctx context.Context, cfg json.RawMessage) (api.TestInfo, error) {
	e, err := a.S.Start(cfg)
	if err != nil {
		m := engineErr(err)
		if m == err { // lỗi đọc JSON của result.ParseConfig: vẫn là cấu hình sai
			m = &api.ValidationError{Fields: []api.FieldError{{Path: "", Message: err.Error()}}}
		}
		return api.TestInfo{}, m
	}
	return testInfo(e), nil
}

func (a EngineAdapter) Current() (api.TestInfo, bool) {
	e, ok := a.S.Current()
	if !ok {
		return api.TestInfo{}, false
	}
	return testInfo(e), true
}

func (a EngineAdapter) Abort(ctx context.Context, id string) error { return engineErr(a.S.Abort(id)) }

func (a EngineAdapter) OperatorAck(ctx context.Context, ack string) error {
	return engineErr(a.S.OperatorAck(ack))
}

func (a EngineAdapter) ListResults(ctx context.Context) ([]api.TestInfo, error) {
	l, err := a.S.ListResults()
	if err != nil {
		return nil, engineErr(err)
	}
	out := make([]api.TestInfo, len(l))
	for i, e := range l {
		out[i] = testInfo(e)
	}
	return out, nil
}

func (a EngineAdapter) Result(ctx context.Context, id string) (json.RawMessage, error) {
	if !result.ValidID(id) {
		return nil, api.ErrNotFound
	}
	r, err := a.S.Result(id)
	if err != nil {
		return nil, engineErr(err)
	}
	return result.Marshal(r)
}

func (a EngineAdapter) ResultFile(ctx context.Context, id, name string) ([]byte, error) {
	if !result.ValidID(id) {
		return nil, api.ErrNotFound
	}
	switch name {
	case result.FileResultJSON, result.FileResultCSV, result.FileSummaryCSV:
	default:
		return nil, api.ErrNotFound
	}
	b, err := a.S.ResultFile(id, name)
	return b, engineErr(err)
}

func (a EngineAdapter) DeleteResult(ctx context.Context, id string) error {
	if !result.ValidID(id) {
		return api.ErrNotFound
	}
	return engineErr(a.S.DeleteResult(id))
}

func (a EngineAdapter) Calibration(ctx context.Context) (json.RawMessage, error) {
	b, err := a.S.Calibration()
	return b, engineErr(err)
}

func (a EngineAdapter) RunCalibration(ctx context.Context, req api.CalibrationRequest) (json.RawMessage, error) {
	b, err := a.S.RunCalibration(ctx, req.IPSizes)
	return b, engineErr(err)
}

func (a EngineAdapter) Selftest(ctx context.Context) (json.RawMessage, error) {
	b, err := a.S.Selftest(ctx)
	return b, engineErr(err)
}
