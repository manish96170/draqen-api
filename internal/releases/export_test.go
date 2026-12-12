package releases

// UnitEventsForTest is the events adapter of the module, for the dbtest that runs the service on the real events unit.
func UnitEventsForTest() Events { return unitEvents{} }
