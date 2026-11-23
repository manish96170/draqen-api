// Package aiprov is the LLM and embedding port (portability.md section 3.10).
//
// Owner feature: F27 (unit I47). Interface, request validation and in-memory Fake only; bedrock, openai-compatible, vertex and ocigenai are
// adapters. Embedding dimension and model id are stored per index by the caller: a provider change is a re-embed job, never a silent mix.
// Prompts and completions are user content: never logged, never in an error text.
package aiprov
