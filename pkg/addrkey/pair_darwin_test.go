package addrkey

const testAddress = "716af87aded1620895eadb525808a420"

var validTestAddresses = []string{
	testAddress,
	"716AF87ADED1620895EADB525808A420",
	"716af87a-ded1-6208-95ea-db525808a420",
	"716AF87A-DED1-6208-95EA-DB525808A420",
}

var invalidTestAddresses = []string{
	"716af87a-ded1620895ea-db525808a420",
	"716af87a-ded1-6208-95ea-db525808a42",
	"716af87aded1620895eadb525808a42",
	"e675a31ea872",
}
