package vebleapi

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHciErrorHint(t *testing.T) {
	rfkill := errors.New("can't init hci: no devices available: (hci0: can't up device: operation not possible due to RF-kill)")
	assert.ErrorContains(t, hciErrorHint(rfkill), "rfkill unblock bluetooth")
	assert.ErrorIs(t, hciErrorHint(rfkill), rfkill)

	perm := errors.New("can't create hci: can't create socket: operation not permitted")
	assert.ErrorContains(t, hciErrorHint(perm), "CAP_NET_ADMIN")

	busy := errors.New("(hci0: can't bind socket to hci user channel: device or resource busy)")
	assert.ErrorContains(t, hciErrorHint(busy), "in use")

	other := errors.New("something else")
	assert.Equal(t, other, hciErrorHint(other))
}
