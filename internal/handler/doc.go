// Package handler holds the driving adapters of the domain components: the CLI commands.
//
// A handler translates an incoming command line into calls on the domain and the result back into output.
//
// CLI commands are one <component>_cli.go per component with a constructor that returns []cli.Command, and further
// files with the same prefix where it grows: [NewFireflyCommands] is in firefly_cli.go, the names of the commands are
// in firefly_names.go, the output of --print-fields in firefly_fields.go, the runs in firefly_single.go and
// firefly_batch.go, the checks of the JSON text in firefly_json.go and firefly_duplicates.go, the output of a dry run
// in firefly_plan.go, the texts of the errors in firefly_errors.go. The commands of the group tools combine several
// operations: tools.go lists them, and each one has a file: tools_edit.go and tools_link.go.
//
// The command init has a component of its own, [domain.Setup]: [NewInitCommand] and the dialogue are in init.go, the
// address that the user types in init_address.go, and saving with the texts of its errors in init_save.go.
//
// It may import internal/domain, internal/port and internal/cli (for the Command type), and it must not import
// internal/adapter. Options arrive as plain structs that a factory in cmd/internal/compose fills from the effective
// configuration; a handler never reads flags, environment variables or the config file.
package handler
