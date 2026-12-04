package settings

import "os"

// ex is the registry example of data-model 03 3.29 as authored in code (testdata/example.json, shared with the database suite). Differences from the
// doc: shell.layout (an unresolved $ref to a defs block that does not exist yet) has a plain object schema and its own refusal test, files.max_upload_bytes
// carries an instance cap below its schema maximum so the clamp is observable, and team.inherit.workflow (D-wfc-6) and service_desk.sender_name_mode
// (project scope) are added.
var ex = func() string {
	b, err := os.ReadFile("testdata/example.json")
	if err != nil {
		panic(err)
	}
	return string(b)
}()
