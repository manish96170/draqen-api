package merge

// Output file names, relative to the output directory.
const (
	FileOpenAPIYAML = "openapi.yaml"
	FileOpenAPIJSON = "openapi.json"
	FilePublicYAML  = "openapi.public.yaml"
	FileOperations  = "operations.json"
)

// Render loads dir, merges it and returns the four generated files by name. Same input, same bytes (RULE-1).
func Render(dir string) (map[string][]byte, error) {
	frags, err := Load(dir)
	if err != nil {
		return nil, err
	}
	res, err := Merge(frags)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	if out[FileOpenAPIYAML], err = YAML(res.Doc); err != nil {
		return nil, err
	}
	if out[FileOpenAPIJSON], err = JSON(res.Doc); err != nil {
		return nil, err
	}
	pub, err := Public(res.Doc)
	if err != nil {
		return nil, err
	}
	if ps := Validate(pub, "public"); len(ps) > 0 {
		return nil, ps
	}
	if out[FilePublicYAML], err = YAML(pub); err != nil {
		return nil, err
	}
	out[FileOperations], err = res.OperationsJSON()
	return out, err
}
