package addrkey

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePair(t *testing.T) {
	p, err := ParsePair(testAddress + "=713f501f0b05beb18ec0947768162d4e")
	require.NoError(t, err)
	assert.Equal(t, testAddress, p.Address)
	assert.Equal(t, []byte{0x71, 0x3f, 0x50, 0x1f, 0x0b, 0x05, 0xbe, 0xb1, 0x8e, 0xc0, 0x94, 0x77, 0x68, 0x16, 0x2d, 0x4e}, p.Key)
}

func TestParsePairAddressFormats(t *testing.T) {
	const key = "713f501f0b05beb18ec0947768162d4e"
	for _, addr := range validTestAddresses {
		p, err := ParsePair(addr + "=" + key)
		require.NoError(t, err, addr)
		assert.Equal(t, addr, p.Address)
	}
	for _, addr := range invalidTestAddresses {
		_, err := ParsePair(addr + "=" + key)
		assert.ErrorIs(t, err, ErrInvalidPairFormat, addr)
	}
}
