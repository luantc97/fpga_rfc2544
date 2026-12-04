package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api/auth"
)

// TLSManager giữ chứng chỉ HTTPS (SEC-01): tự sinh chứng chỉ tự ký ECDSA P-256 lần đầu, cho thay bằng chứng chỉ
// riêng, đổi nóng không cần khởi động lại.
type TLSManager struct {
	certPath, keyPath string
	hosts             []string
	mu                sync.RWMutex
	cert              *tls.Certificate
	selfSigned        bool
}

// TLSInfo mô tả chứng chỉ đang dùng (GET /system/tls).
type TLSInfo struct {
	Subject    string   `json:"subject"`
	Issuer     string   `json:"issuer"`
	DNSNames   []string `json:"dns_names"`
	IPs        []string `json:"ip_addresses"`
	NotBefore  string   `json:"not_before"`
	NotAfter   string   `json:"not_after"`
	SelfSigned bool     `json:"self_signed"`
	SHA256     string   `json:"sha256"` // dấu vân tay để người dùng so với cảnh báo của trình duyệt / --fingerprint của CLI
}

// LoadOrCreateTLS đọc certPath/keyPath; nếu chưa có thì sinh chứng chỉ tự ký cho hosts (tên và địa chỉ IP) và lưu lại.
func LoadOrCreateTLS(certPath, keyPath string, hosts []string) (*TLSManager, error) {
	m := &TLSManager{certPath: certPath, keyPath: keyPath, hosts: hosts}
	cb, err1 := os.ReadFile(certPath)
	kb, err2 := os.ReadFile(keyPath)
	if err1 == nil && err2 == nil {
		if err := m.set(cb, kb, false); err != nil {
			return nil, err
		}
		return m, nil
	}
	if !errors.Is(err1, os.ErrNotExist) && err1 != nil {
		return nil, err1
	}
	if err := m.Regenerate(); err != nil {
		return nil, err
	}
	return m, nil
}

// Regenerate sinh lại chứng chỉ tự ký.
func (m *TLSManager) Regenerate() error {
	cb, kb, err := SelfSigned(m.hosts, time.Now())
	if err != nil {
		return err
	}
	if err := m.write(cb, kb); err != nil {
		return err
	}
	return m.set(cb, kb, true)
}

// Replace thay bằng chứng chỉ riêng (PEM). Kiểm cặp khóa khớp và chứng chỉ còn hạn.
func (m *TLSManager) Replace(certPEM, keyPEM []byte) error {
	c, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return fmt.Errorf("chứng chỉ hoặc khóa sai: %w", err)
	}
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		return fmt.Errorf("chứng chỉ sai: %w", err)
	}
	if time.Now().After(leaf.NotAfter) {
		return errors.New("chứng chỉ đã hết hạn")
	}
	if err := m.write(certPEM, keyPEM); err != nil {
		return err
	}
	return m.set(certPEM, keyPEM, false)
}

func (m *TLSManager) write(cb, kb []byte) error {
	if m.certPath == "" {
		return nil
	}
	if err := auth.WriteFileAtomic(m.keyPath, kb, 0o600); err != nil {
		return err
	}
	return auth.WriteFileAtomic(m.certPath, cb, 0o644)
}

func (m *TLSManager) set(cb, kb []byte, selfSigned bool) error {
	c, err := tls.X509KeyPair(cb, kb)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		return err
	}
	c.Leaf = leaf
	if !selfSigned {
		selfSigned = leaf.Issuer.String() == leaf.Subject.String() && leaf.CheckSignatureFrom(leaf) == nil
	}
	m.mu.Lock()
	m.cert, m.selfSigned = &c, selfSigned
	m.mu.Unlock()
	return nil
}

// GetCertificate dùng cho tls.Config.
func (m *TLSManager) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cert, nil
}

// TLSConfig trả cấu hình TLS ≥ 1.2 dùng chứng chỉ hiện hành.
func (m *TLSManager) TLSConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: m.GetCertificate}
}

// Info mô tả chứng chỉ hiện hành.
func (m *TLSManager) Info() TLSInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l := m.cert.Leaf
	sum := sha256.Sum256(l.Raw)
	ips := []string{}
	for _, ip := range l.IPAddresses {
		ips = append(ips, ip.String())
	}
	dns := l.DNSNames
	if dns == nil {
		dns = []string{}
	}
	return TLSInfo{Subject: l.Subject.String(), Issuer: l.Issuer.String(), DNSNames: dns, IPs: ips,
		NotBefore: l.NotBefore.UTC().Format(time.RFC3339), NotAfter: l.NotAfter.UTC().Format(time.RFC3339),
		SelfSigned: m.selfSigned, SHA256: hex.EncodeToString(sum[:])}
}

// SelfSigned sinh chứng chỉ tự ký ECDSA P-256, hạn 10 năm, cho các tên/địa chỉ trong hosts (luôn thêm localhost và
// 127.0.0.1).
func SelfSigned(hosts []string, now time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, nil, err
	}
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "tputd", Organization: []string{"RFC 2544 tester"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	seen := map[string]bool{}
	for _, h := range append([]string{"localhost", "127.0.0.1"}, hosts...) {
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		if ip := net.ParseIP(h); ip != nil {
			tpl.IPAddresses = append(tpl.IPAddresses, ip)
		} else {
			tpl.DNSNames = append(tpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	kder, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}), nil
}

// RedirectHandler trả handler cho cổng HTTP: chuyển mọi yêu cầu sang HTTPS ở httpsPort (SEC-01).
func RedirectHandler(httpsPort int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
			host = "[" + host + "]"
		}
		target := "https://" + host
		if httpsPort != 443 {
			target += ":" + strconv.Itoa(httpsPort)
		}
		http.Redirect(w, r, target+r.URL.RequestURI(), http.StatusPermanentRedirect)
	})
}
