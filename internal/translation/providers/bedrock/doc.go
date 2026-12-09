// Package bedrock is the Amazon Bedrock adapter: translation through the Converse API with a JSON item protocol.
// Credentials come from the SDK chain of the aws.Config the caller passes in; the package never reads the
// environment and never logs a prompt or a reply. Tokens are not metered as AI tokens (D-F24-3): only characters
// are billed, tokens only produce the cost estimate.
package bedrock
