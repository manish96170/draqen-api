package bootstrap

import "context"

const stub = "bootstrap: not implemented (F00-U23)"

// Load reads env and instance_config; errors list every missing variable.
func Load() (Settings, error) { panic(stub) }

// Build assembles the App with only the pools the profile permits; Register failures name the module.
func Build(ctx context.Context, p Profile, mods ...Module) (*App, error) { panic(stub) }
