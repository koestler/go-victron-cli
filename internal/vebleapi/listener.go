package vebleapi

// listenerBufferSize is the number of packets buffered per listener before new packets are dropped.
const listenerBufferSize = 16

// Listener receives packets from an Adapter.
type Listener struct {
	adapter *Adapter
	filter  string // name or address; empty for the default listener
	packets chan Packet
}

// Drain returns the channel on which packets are delivered.
// The channel is closed when End is called or the Adapter is closed.
func (l *Listener) Drain() <-chan Packet {
	return l.packets
}

// End unregisters the listener and closes its channel. It is safe to call End multiple times.
func (l *Listener) End() {
	l.adapter.removeListener(l)
}
