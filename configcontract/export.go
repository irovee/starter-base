package configcontract

import (
	"fmt"
	"io"
	"sort"
)

func WriteList(w io.Writer, catalog Catalog) error {
	for _, manifest := range catalog.Manifests {
		if _, err := fmt.Fprintf(w, "Module: %s\n", manifest.Module); err != nil {
			return err
		}
		items := append([]EnvVar(nil), manifest.Env...)
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		for _, item := range items {
			defaultValue := RedactedDefault(item)
			if defaultValue != "" {
				defaultValue = " default=" + defaultValue
			}
			if _, err := fmt.Fprintf(w, "- %s kind=%s required=%t sensitive=%t%s\n", item.Name, item.Kind, item.Required, item.Sensitive, defaultValue); err != nil {
				return err
			}
		}
	}
	return nil
}

func WriteMarkdown(w io.Writer, catalog Catalog, env string) error {
	title := "Environment Config Contract"
	if env != "" {
		title += " (" + env + ")"
	}
	if _, err := fmt.Fprintf(w, "# %s\n\n", title); err != nil {
		return err
	}
	for _, manifest := range catalog.Manifests {
		if _, err := fmt.Fprintf(w, "## %s\n\n", manifest.Module); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, "| Name | Kind | Required | Sensitive | Kubernetes | Default | Description |"); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, "| --- | --- | --- | --- | --- | --- | --- |"); err != nil {
			return err
		}
		items := append([]EnvVar(nil), manifest.Env...)
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		for _, item := range items {
			kube := ""
			switch {
			case item.Kubernetes.Secret != "":
				kube = "secret/" + item.Kubernetes.Secret + ":" + item.Kubernetes.Key
			case item.Kubernetes.ConfigMap != "":
				kube = "configmap/" + item.Kubernetes.ConfigMap + ":" + item.Kubernetes.Key
			}
			if _, err := fmt.Fprintf(w, "| `%s` | %s | %t | %t | %s | %s | %s |\n",
				item.Name,
				escapeCell(item.Kind),
				item.Required,
				item.Sensitive,
				escapeCell(kube),
				escapeCell(RedactedDefault(item)),
				escapeCell(item.Description),
			); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
	}
	return nil
}

func escapeCell(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '|' || r == '\n' || r == '\r' {
			out = append(out, ' ')
			continue
		}
		out = append(out, r)
	}
	return string(out)
}
