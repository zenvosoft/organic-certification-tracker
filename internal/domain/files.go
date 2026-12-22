package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"zenvosoft.com/organic-certification-tracker/internal/platform/fault"
	"zenvosoft.com/organic-certification-tracker/internal/platform/store"
)

// Attach stores a scanned document of a certificate.
func (s *Service) Attach(actor string, id int64, name string, raw []byte) error {
	kind := ""
	switch {
	case strings.HasPrefix(string(raw), "%PDF-"):
		kind = "application/pdf"
	case strings.HasPrefix(string(raw), "\x89PNG\r\n\x1a\n"):
		kind = "image/png"
	case strings.HasPrefix(string(raw), "\xff\xd8\xff"):
		kind = "image/jpeg"
	default:
		return fault.Invalid("file", "Choose a PDF, PNG or JPEG file.")
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	if err := s.keepFile(hash, raw); err != nil {
		return err
	}
	_, err := s.change(actor, "attached file", "certificate", func(tx *store.Tx) (int64, string, error) {
		if _, err := s.certificates.Get(tx, id); err != nil {
			return 0, "", err
		}
		if _, dup := s.attachments.First(tx, func(a Attachment) bool { return a.CertificateID == id && a.Hash == hash }); dup {
			return 0, "", fault.Invalid("file", "This file is already attached.")
		}
		return id, name, s.attachments.Insert(tx, &Attachment{CertificateID: id, Name: name, Type: kind, Size: len(raw), Hash: hash, By: actor})
	})
	return err
}

// keepFile writes the file under its hash, so the same file is kept once.
func (s *Service) keepFile(hash string, raw []byte) error {
	if err := os.MkdirAll(s.files, 0o700); err != nil {
		return err
	}
	target := filepath.Join(s.files, hash)
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	tmp, err := os.CreateTemp(s.files, "new-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(raw)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), target)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// File returns an attachment and its content. It checks that the file was not
// changed on the disk.
func (s *Service) File(id int64) (Attachment, []byte, error) {
	a, err := read(s, func(tx *store.Tx) (Attachment, error) { return s.attachments.Get(tx, id) })
	if err != nil {
		return a, nil, err
	}
	raw, err := os.ReadFile(filepath.Join(s.files, a.Hash))
	if err != nil {
		return a, nil, fault.Invalid("", "The file is missing in the data folder. Restore it from your backup.")
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != a.Hash {
		return a, nil, fault.Invalid("", "The file was changed outside the application and is not shown.")
	}
	return a, raw, nil
}
