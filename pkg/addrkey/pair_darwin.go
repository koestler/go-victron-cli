package addrkey

// addressPattern matches a CoreBluetooth device UUID: 32 hex digits as reported by go-ble,
// or the dashed 8-4-4-4-12 form used by Apple's NSUUID.uuidString.
// See https://developer.apple.com/documentation/foundation/nsuuid/uuidstring
const addressPattern = `[0-9a-fA-F]{32}|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`
