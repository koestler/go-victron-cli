//go:build !darwin

package addrkey

const testAddress = "e6:75:a3:1e:a8:72"

var validTestAddresses = []string{"e675a31ea872", "E6:75:A3:1E:A8:72", "e6-75-a3-1e-a8-72"}

var invalidTestAddresses = []string{"e6:75-a3:1e:a8:72", "e6:75:a3:1e:a8", "e675a31ea87", "e675a31ea872ff", "e6:75:a3:1e:a8:7g"}
