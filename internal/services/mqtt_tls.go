package services

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// MQTTTLSIssue describes one run of the MQTT TLS certificate generator.
type MQTTTLSIssue struct {
	CertPath  string   // server certificate (PEM)
	KeyPath   string   // server private key (PEM)
	CAPath    string   // CA certificate (PEM), the one devices trust
	CAKeyPath string   // CA private key (PEM); written only when NewCA is set
	Names     []string // normalised by mqttCertNames; the first one becomes the CN
	NewCA     bool     // create a new CA; otherwise sign with the CA key at CAKeyPath
}

// IssueMQTTTLS writes the server certificate and key, and the CA when NewCA is set.
// Files are first written under temporary names and renamed at the end, so a run that
// fails before the rename leaves the previous set untouched.
func IssueMQTTTLS(in MQTTTLSIssue) (*MQTTTLSResult, error) {
	if len(in.Names) == 0 {
		return nil, errors.New("no certificate names")
	}

	var (
		caCert *x509.Certificate
		caKey  *ecdsa.PrivateKey
		caFile []byte
		caKeyF []byte
	)
	if in.NewCA {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("ca key: %w", err)
		}
		serial, err := randomSerial()
		if err != nil {
			return nil, err
		}
		tmpl := &x509.Certificate{
			SerialNumber:          serial,
			Subject:               pkix.Name{CommonName: "Cogitor IoT CA " + time.Now().UTC().Format("2006-01-02")},
			NotBefore:             time.Now(),
			NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
			IsCA:                  true,
			KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
			BasicConstraintsValid: true,
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			return nil, fmt.Errorf("ca cert: %w", err)
		}
		if caCert, err = x509.ParseCertificate(der); err != nil {
			return nil, fmt.Errorf("ca cert: %w", err)
		}
		caKey = key
		caFile = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		if caKeyF, err = encodeECKeyPEM(key); err != nil {
			return nil, err
		}
	} else {
		var err error
		caCert, caKey, err = loadCA(in.CAPath, in.CAKeyPath)
		if err != nil {
			return nil, err
		}
	}

	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("server key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	srvTmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: in.Names[0]},
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	srvTmpl.DNSNames, srvTmpl.IPAddresses = mqttSANs(in.Names)
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		return nil, fmt.Errorf("server cert: %w", err)
	}
	srvKeyF, err := encodeECKeyPEM(srvKey)
	if err != nil {
		return nil, err
	}

	files := []pemFile{
		{path: in.CertPath, data: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER})},
		{path: in.KeyPath, data: srvKeyF},
	}
	if in.NewCA {
		files = append(files, pemFile{path: in.CAPath, data: caFile}, pemFile{path: in.CAKeyPath, data: caKeyF})
	}
	if err := writeFilesAtomically(files); err != nil {
		return nil, err
	}

	sum := sha256.Sum256(caCert.Raw)
	return &MQTTTLSResult{
		CertPath: in.CertPath,
		KeyPath:  in.KeyPath,
		CAPath:   in.CAPath,
		CAKey:    in.CAKeyPath,
		CASHA256: hex.EncodeToString(sum[:]),
		Hosts:    in.Names,
	}, nil
}

// RegenerateMQTTTLS reissues the broker certificate at the configured MQTT TLS paths.
// The names are the requested hosts, the broker host, and the names already on the
// current certificate, so a reissue does not drop a name devices still use. With
// newCA false the certificate is signed by the existing CA, whose key is ca-key.pem
// next to MQTT_TLS_CA. With newCA true a new CA is created, and every device must
// trust it. The broker reads its certificate at start, so it must be restarted.
func (p *Platform) RegenerateMQTTTLS(hosts []string, newCA bool) (*MQTTTLSResult, error) {
	certPath, keyPath, caPath := p.Cfg.MQTT.TLSCert, p.Cfg.MQTT.TLSKey, p.Cfg.MQTT.TLSCA
	if certPath == "" || keyPath == "" || caPath == "" {
		return nil, errors.New("MQTT_TLS_CERT, MQTT_TLS_KEY and MQTT_TLS_CA must all be set")
	}
	for _, path := range []string{certPath, keyPath, caPath} {
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("%s must be an absolute path to regenerate certificates", path)
		}
	}
	all := append([]string{}, hosts...)
	all = append(all, p.Cfg.Platform.BrokerHostPublic)
	all = append(all, currentCertNames(certPath)...)
	names, err := mqttCertNames(all)
	if err != nil {
		return nil, err
	}
	return IssueMQTTTLS(MQTTTLSIssue{
		CertPath:  certPath,
		KeyPath:   keyPath,
		CAPath:    caPath,
		CAKeyPath: filepath.Join(filepath.Dir(caPath), "ca-key.pem"),
		Names:     names,
		NewCA:     newCA,
	})
}

// currentCertNames returns the CN and SAN names of the certificate at path, or nil if
// it cannot be read.
func currentCertNames(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil
	}
	names := append([]string{cert.Subject.CommonName}, cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		names = append(names, ip.String())
	}
	return names
}

// loadCA reads the CA certificate and its key, and checks that they belong together.
func loadCA(caPath, caKeyPath string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	raw, err := os.ReadFile(caPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read CA certificate: %w", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, nil, fmt.Errorf("%s is not a PEM certificate", caPath)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse CA certificate: %w", err)
	}
	keyRaw, err := os.ReadFile(caKeyPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("CA key %s not found: this CA was created before its key was saved, so the certificate must be reissued with new_ca", caKeyPath)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read CA key: %w", err)
	}
	keyBlock, _ := pem.Decode(keyRaw)
	if keyBlock == nil {
		return nil, nil, fmt.Errorf("%s is not a PEM key", caKeyPath)
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse CA key: %w", err)
	}
	if !key.PublicKey.Equal(cert.PublicKey) {
		return nil, nil, errors.New("CA key does not match the CA certificate")
	}
	return cert, key, nil
}

type pemFile struct {
	path string
	data []byte
}

// writeFilesAtomically writes every file under a temporary name first, then renames
// them into place. A failure while writing removes the temporary files.
func writeFilesAtomically(files []pemFile) error {
	tmps := make([]string, 0, len(files))
	cleanup := func() {
		for _, tmp := range tmps {
			_ = os.Remove(tmp)
		}
	}
	for _, f := range files {
		if err := os.MkdirAll(filepath.Dir(f.path), 0700); err != nil {
			cleanup()
			return fmt.Errorf("create %s: %w", filepath.Dir(f.path), err)
		}
		tmp := f.path + ".tmp"
		if err := os.WriteFile(tmp, f.data, 0600); err != nil {
			cleanup()
			return fmt.Errorf("write %s: %w", tmp, err)
		}
		tmps = append(tmps, tmp)
	}
	for i, f := range files {
		if err := os.Rename(tmps[i], f.path); err != nil {
			cleanup()
			return fmt.Errorf("replace %s (earlier files were already replaced): %w", f.path, err)
		}
	}
	return nil
}

func encodeECKeyPEM(key *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
}

// randomSerial returns a positive random certificate serial number.
func randomSerial() (*big.Int, error) {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, fmt.Errorf("serial: %w", err)
	}
	return n.Add(n, big.NewInt(1)), nil
}
