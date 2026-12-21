package codemode

import (
	"crypto/rand"
	"errors"
	"fmt"
)

const cellIDAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"
const cellIDCandidates = 8

// NewCellID draws a candidate using four uniformly random Crockford base32 symbols.
func NewCellID() (string, error) {
	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate script cell ID: %w", err)
	}
	id := [5]byte{'s'}
	for i, b := range raw {
		id[i+1] = cellIDAlphabet[b&31] // 256 is a multiple of 32.
	}
	return string(id[:]), nil
}

// MintCellID draws at most eight candidates, returning the first successful reservation.
func MintCellID(reserve func(string) (bool, error)) (string, error) {
	for range cellIDCandidates {
		id, err := NewCellID()
		if err != nil {
			return "", err
		}
		ok, err := reserve(id)
		if err != nil {
			return "", err
		}
		if ok {
			return id, nil
		}
	}
	return "", errors.New("script cell ID unavailable after eight draws")
}
