package addrkey

import (
	"encoding/hex"
	"errors"
	"regexp"
)

type Pair struct {
	Address string
	Key     []byte
}

var pairMatcher = regexp.MustCompile(`^(` + addressPattern + `)=([0-9a-f]{32})$`)

var ErrInvalidPairFormat = errors.New("invalid mac key pair format")

func ParsePair(arg string) (p Pair, err error) {
	m := pairMatcher.FindStringSubmatch(arg)
	if m == nil {
		return p, ErrInvalidPairFormat
	}
	addressStr := m[1]
	keyStr := m[2]

	p.Address = addressStr
	p.Key, err = hex.DecodeString(keyStr)
	if err != nil {
		return p, err
	}

	return p, nil
}
