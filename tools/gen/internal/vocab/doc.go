// Package vocab is the one decoder of the merged catalogues (events.merged.yaml and permissions.merged.yaml) shared by the generators
// eventcat, permcat and registries. Owner feature: F00 (U76). It owns the line scanner, the record and column decoding, the event
// routing rules and the closed vocabulary that registries validates module registries against. The generators keep only their
// emitters; none of them may re-implement decoding, so an unknown section or column fails the same way in all three.
package vocab
