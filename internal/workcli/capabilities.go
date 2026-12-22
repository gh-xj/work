package workcli

import (
	"fmt"
	"reflect"
	"strings"
	"unicode"
)

// CapabilitiesCmd prints the CLI surface so an agent can discover what this
// binary actually supports instead of relying on documentation that may
// describe another version. The listing is derived from the CLI struct
// tags (the same tags kong parses), so it cannot drift from the real
// commands and flags. It never touches the store.
type CapabilitiesCmd struct{}

type capabilityFlag struct {
	Name       string `json:"name"`
	Short      string `json:"short,omitempty"`
	Type       string `json:"type"`
	Help       string `json:"help,omitempty"`
	Default    string `json:"default,omitempty"`
	Env        string `json:"env,omitempty"`
	Repeatable bool   `json:"repeatable,omitempty"`
}

type capabilityArg struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Help     string `json:"help,omitempty"`
	Required bool   `json:"required"`
	Variadic bool   `json:"variadic,omitempty"`
}

type capabilityCommand struct {
	Name  string           `json:"name"`
	Help  string           `json:"help,omitempty"`
	Args  []capabilityArg  `json:"args"`
	Flags []capabilityFlag `json:"flags"`
}

// kebab turns a Go field name into the flag/command name kong derives from
// it when no explicit name tag is present: DryRun -> dry-run, ID -> id,
// JSON -> json, Ls -> ls.
func kebab(name string) string {
	runes := []rune(name)
	var b strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) {
			prevLower := i > 0 && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1]))
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if i > 0 && (prevLower || nextLower) {
				b.WriteByte('-')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

func fieldName(f reflect.StructField) string {
	if name := f.Tag.Get("name"); name != "" {
		return name
	}
	return kebab(f.Name)
}

func typeName(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Bool:
		return "bool"
	case reflect.String:
		return "string"
	case reflect.Slice:
		return "[]" + typeName(t.Elem())
	default:
		return t.Kind().String()
	}
}

func flagOf(f reflect.StructField) capabilityFlag {
	return capabilityFlag{
		Name:       fieldName(f),
		Short:      f.Tag.Get("short"),
		Type:       typeName(f.Type),
		Help:       f.Tag.Get("help"),
		Default:    f.Tag.Get("default"),
		Env:        f.Tag.Get("env"),
		Repeatable: f.Type.Kind() == reflect.Slice,
	}
}

// capabilities reflects over the CLI struct: fields tagged cmd:"" are
// commands, the other exported fields are global flags.
func capabilities() (global []capabilityFlag, commands []capabilityCommand) {
	// kong adds --help itself; it is not a struct field.
	global = []capabilityFlag{{
		Name: "help", Short: "h", Type: "bool",
		Help: "Show context-sensitive help.",
	}}
	commands = []capabilityCommand{}
	t := reflect.TypeOf(CLI{})
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" { // unexported: writers, not flags
			continue
		}
		if _, isCmd := f.Tag.Lookup("cmd"); !isCmd {
			global = append(global, flagOf(f))
			continue
		}
		cmd := capabilityCommand{
			Name:  fieldName(f),
			Help:  f.Tag.Get("help"),
			Args:  []capabilityArg{},
			Flags: []capabilityFlag{},
		}
		ct := f.Type
		for j := 0; j < ct.NumField(); j++ {
			cf := ct.Field(j)
			if _, isArg := cf.Tag.Lookup("arg"); isArg {
				_, optional := cf.Tag.Lookup("optional")
				cmd.Args = append(cmd.Args, capabilityArg{
					Name:     fieldName(cf),
					Type:     typeName(cf.Type),
					Help:     cf.Tag.Get("help"),
					Required: !optional,
					Variadic: cf.Type.Kind() == reflect.Slice,
				})
				continue
			}
			cmd.Flags = append(cmd.Flags, flagOf(cf))
		}
		commands = append(commands, cmd)
	}
	return global, commands
}

func (c *CapabilitiesCmd) Run(g *CLI) error {
	global, commands := capabilities()
	if g.JSON {
		return g.emit(map[string]any{
			"name":         binaryName,
			"version":      effectiveAppVersion(),
			"commit":       appCommit,
			"date":         appDate,
			"global_flags": global,
			"commands":     commands,
		})
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s (%s, %s)\n\ncommands:\n", binaryName, effectiveAppVersion(), appCommit, appDate)
	for _, cmd := range commands {
		fmt.Fprintf(&b, "  %s\t%s\n", cmd.Name, cmd.Help)
		for _, arg := range cmd.Args {
			fmt.Fprintf(&b, "      <%s>\t%s\n", arg.Name, arg.Help)
		}
		for _, flag := range cmd.Flags {
			fmt.Fprintf(&b, "      --%s\t%s\n", flag.Name, flag.Help)
		}
	}
	b.WriteString("\nglobal flags:\n")
	for _, flag := range global {
		fmt.Fprintf(&b, "  --%s\t%s\n", flag.Name, flag.Help)
	}
	_, err := fmt.Fprint(g.stdout(), b.String())
	return err
}
