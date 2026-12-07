package main

type kind int

// Object kinds of the OpenAPI 3.1 document. The table below is the single place that says, for every object type,
// which keys are names and which x- keys are extensions that normalise must validate.
const (
	kRoot kind = iota + 1
	kLeaf      // fixed fields, extensions allowed, no walked children (Info, Contact, License, XML, ServerVariable, OAuthFlow, Discriminator, Example)
	kInfo
	kTag
	kExtDocs
	kServer
	kComponents
	kPaths
	kPathItem
	kOperation
	kParam // Parameter and Header
	kReqBody
	kMedia
	kEncoding
	kResponses
	kResponse
	kCallback
	kLink
	kSecScheme
	kFlows
	kSchema
	nmSchema // name-keyed maps: every key is a name, an x- key is NOT an extension (x-request-id is a legal header or property)
	nmMedia
	nmParam
	nmLink
	nmExample
	nmEncoding
	nmReqBody
	nmSecScheme
	nmCallback
	nmPathItem
	nmResponse
	nmServerVar
	arSchema // arrays
	arParam
	arServer
	arTag
)

type spec struct {
	child  kind            // names and arrays: kind of every entry; ext maps: kind of the non-x entries
	names  bool            // every key is a name
	array  bool            // a list of child
	ext    bool            // names plus x- extensions (Responses, Callback, Paths)
	prefix string          // ext maps: required prefix of a name ("/" for Paths)
	noExt  bool            // ext maps: x- keys are not part of our contract and fail
	fields map[string]kind // fixed objects: the keys that hold walked children; every other key is a keyword or a payload
}

// Not walked on purpose, because their keys or values are names or payloads, not objects: Discriminator.mapping, OAuthFlow.scopes,
// Link.parameters and requestBody, security requirement objects, Server.variables enum, and the schema payload keywords
// example, default, const, enum, a list-valued examples, and Example.value and externalValue.
var specs = map[kind]*spec{
	kRoot:    {fields: map[string]kind{"paths": kPaths, "webhooks": nmPathItem, "components": kComponents, "servers": arServer, "info": kInfo, "tags": arTag, "externalDocs": kExtDocs}},
	kLeaf:    {},
	kTag:     {fields: map[string]kind{"externalDocs": kExtDocs}},
	kExtDocs: {},
	kInfo:    {fields: map[string]kind{"contact": kLeaf, "license": kLeaf}},
	kServer:  {fields: map[string]kind{"variables": nmServerVar}},
	kComponents: {fields: map[string]kind{"schemas": nmSchema, "responses": nmResponse, "parameters": nmParam, "examples": nmExample,
		"requestBodies": nmReqBody, "headers": nmParam, "securitySchemes": nmSecScheme, "links": nmLink, "callbacks": nmCallback, "pathItems": nmPathItem}},
	kPaths: {ext: true, child: kPathItem, prefix: "/", noExt: true},
	kPathItem: {fields: map[string]kind{"get": kOperation, "put": kOperation, "post": kOperation, "delete": kOperation, "options": kOperation,
		"head": kOperation, "patch": kOperation, "trace": kOperation, "parameters": arParam, "servers": arServer}},
	kOperation: {fields: map[string]kind{"parameters": arParam, "requestBody": kReqBody, "responses": kResponses, "callbacks": nmCallback, "servers": arServer, "externalDocs": kExtDocs}},
	kParam:     {fields: map[string]kind{"schema": kSchema, "content": nmMedia, "examples": nmExample}},
	kReqBody:   {fields: map[string]kind{"content": nmMedia}},
	kMedia:     {fields: map[string]kind{"schema": kSchema, "examples": nmExample, "encoding": nmEncoding}},
	kEncoding:  {fields: map[string]kind{"headers": nmParam}},
	kResponses: {ext: true, child: kResponse},
	kResponse:  {fields: map[string]kind{"headers": nmParam, "content": nmMedia, "links": nmLink}},
	kCallback:  {ext: true, child: kPathItem},
	kLink:      {fields: map[string]kind{"server": kServer}},
	kSecScheme: {fields: map[string]kind{"flows": kFlows}},
	kFlows:     {fields: map[string]kind{"implicit": kLeaf, "password": kLeaf, "clientCredentials": kLeaf, "authorizationCode": kLeaf}},
	kSchema: {fields: map[string]kind{"properties": nmSchema, "patternProperties": nmSchema, "$defs": nmSchema, "definitions": nmSchema,
		"dependentSchemas": nmSchema, "items": kSchema, "additionalProperties": kSchema, "not": kSchema, "if": kSchema, "then": kSchema,
		"else": kSchema, "contains": kSchema, "propertyNames": kSchema, "unevaluatedItems": kSchema, "unevaluatedProperties": kSchema,
		"contentSchema": kSchema, "allOf": arSchema, "anyOf": arSchema, "oneOf": arSchema, "prefixItems": arSchema,
		"discriminator": kLeaf, "xml": kLeaf, "externalDocs": kExtDocs}},
	nmSchema: {names: true, child: kSchema}, nmMedia: {names: true, child: kMedia}, nmParam: {names: true, child: kParam},
	nmLink: {names: true, child: kLink}, nmExample: {names: true, child: kLeaf}, nmEncoding: {names: true, child: kEncoding},
	nmReqBody: {names: true, child: kReqBody}, nmSecScheme: {names: true, child: kSecScheme}, nmCallback: {names: true, child: kCallback},
	nmPathItem: {names: true, child: kPathItem}, nmResponse: {names: true, child: kResponse}, nmServerVar: {names: true, child: kLeaf},
	arSchema: {array: true, child: kSchema}, arParam: {array: true, child: kParam}, arServer: {array: true, child: kServer}, arTag: {array: true, child: kTag},
}
