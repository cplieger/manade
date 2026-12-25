package store

// Every table's prefix byte. A prefix is unique across the schema and names
// the table in the change feed, so a prefix is never reused for another table.
const (
	prefixDerived    byte = 0x01
	prefixScaleSets  byte = 0x02
	prefixRoutes     byte = 0x03
	prefixJournal    byte = 0x04
	prefixRuns       byte = 0x05
	prefixBlobs      byte = 0x06
	prefixExits      byte = 0x07
	prefixHostEvents byte = 0x08
	prefixProbes     byte = 0x09
	prefixHostSeen   byte = 0x0a
	prefixCA         byte = 0x0b
	prefixJoins      byte = 0x0c
	prefixPins       byte = 0x0d
	prefixBindings   byte = 0x0e
	prefixLeftovers  byte = 0x0f
	prefixDrainJobs  byte = 0x10
)
