package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/config"
)

func (a *app) configCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show settings and paths; set or unset a key",
		Long: "Keys: " + keyList() + `.
The Soloist API key is not a config key: it lives in its own file
(` + "`tonearm config path`" + ` shows where) or in ` + config.APIKeyEnv + `.`,
	}
	cmd.AddCommand(a.configShowCmd(), a.configSetCmd(), a.configUnsetCmd(), a.configPathCmd())
	return cmd
}

func keyList() string {
	s := ""
	for i, k := range config.Keys {
		if i > 0 {
			s += ", "
		}
		s += k.Name
	}
	return s
}

func (a *app) configShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show every key, its value and where it came from",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			file, err := config.LoadFile(a.paths)
			if err != nil {
				return err
			}
			eff, err := a.config()
			if err != nil {
				return err
			}
			type row struct {
				Key    string `json:"key"`
				Value  string `json:"value"`
				Source string `json:"source"`
				Help   string `json:"help"`
			}
			rows := make([]row, 0, len(config.Keys))
			for _, k := range config.Keys {
				v, _ := eff.Get(k.Name)
				fv, _ := file.Get(k.Name)
				src := "default"
				switch {
				case v != fv:
					src = k.Env
				case v != "":
					src = "config.json"
				}
				rows = append(rows, row{Key: k.Name, Value: v, Source: src, Help: k.Help})
			}
			if a.jsonOut {
				return a.writeJSON(newList(rows, len(rows), ""))
			}
			table := make([][]string, 0, len(rows))
			for _, r := range rows {
				table = append(table, []string{r.Key, cmpOr(r.Value, "-"), r.Source})
			}
			a.printTable([]string{"KEY", "VALUE", "SOURCE"}, table)
			return nil
		},
	}
}

func (a *app) configSetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a key in config.json",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.saveKey(cmd, args[0], args[1])
		},
	}
}

func (a *app) configUnsetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove a key from config.json",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.saveKey(cmd, args[0], "")
		},
	}
}

func (a *app) saveKey(cmd *cobra.Command, name, value string) error {
	if _, ok := config.LookupKey(name); !ok {
		_, err := config.Config{}.Get(name)
		return usageError(cmd, err)
	}
	c, err := config.LoadFile(a.paths)
	if err != nil {
		return err
	}
	if c, err = c.With(name, value); err != nil {
		return usageError(cmd, err)
	}
	if err := config.Save(a.paths, c); err != nil {
		return err
	}
	if a.jsonOut {
		return a.writeJSON(map[string]string{"key": name, "value": value})
	}
	if value == "" {
		fmt.Fprintf(a.stdout, "unset %s\n", name)
	} else {
		fmt.Fprintf(a.stdout, "%s = %s\n", name, value)
	}
	return nil
}

func (a *app) configPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Show where tonearm keeps its files",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p := map[string]string{
				"config":          a.paths.ConfigFile(),
				"api_key_file":    a.paths.APIKeyFile(),
				"database":        a.paths.DBFile(),
				"soloist_data":    a.paths.SoloistDataDir(),
				"soloist_cache":   a.paths.SoloistCacheDir(),
				"default_soloist": a.paths.DefaultSoloistPath(),
			}
			if a.jsonOut {
				return a.writeJSON(p)
			}
			a.printFields("config", p["config"], "api key file", p["api_key_file"], "database", p["database"],
				"soloist data", p["soloist_data"], "soloist cache", p["soloist_cache"], "default soloist", p["default_soloist"])
			return nil
		},
	}
}
