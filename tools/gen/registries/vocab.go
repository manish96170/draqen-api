package main

import "github.com/manish96170/draqen-api/tools/gen/internal/vocab"

// Vocab is the closed vocabulary of the merged catalogues, decoded by the shared U76 decoder.
type Vocab = vocab.Names

func loadVocab(catalog string, verify bool) (Vocab, error) { return vocab.Load(catalog, verify) }
