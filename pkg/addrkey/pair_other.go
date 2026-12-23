//go:build !darwin

package addrkey

// addressPattern matches a MAC address as 12 hex digits, or as 6 hex pairs separated by ':' or by '-'.
const addressPattern = `[0-9a-fA-F]{12}|(?:[0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}|(?:[0-9a-fA-F]{2}-){5}[0-9a-fA-F]{2}`
