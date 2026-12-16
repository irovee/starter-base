package env

import (
	"bufio"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

var localDotEnvSearchRootsFunc = localDotEnvSearchRoots
var runningUnderGoTestFunc = runningUnderGoTest

// LoadLocalDotEnvForModules loads local developer env files for the supplied
// module names. Existing OS environment values always win over file values.
//
// Files are loaded in this order when present:
//   - modules/<module>/.env
//   - modules/<module>/.env.local
//   - <module-dir>/.env
//   - <module-dir>/.env.local
//   - <repository-root>/env.sit.local (local service binaries only)
//
// The module-dir fallback is what makes `go run ./cmd/server` from inside a
// module work, while the modules/<module> path supports running from repo root.
func LoadLocalDotEnvForModules(modules ...string) error {
	if !shouldLoadLocalDotEnv() {
		return nil
	}
	return loadLocalDotEnvForModules(true, modules...)
}

// LoadLocalDotEnvForModulesForced loads module-local dotenv files without
// checking APP_ENV/EDUCATION_LOAD_DOTENV first. Existing OS environment values
// still win over file values. Use this only in local bootstrap paths where a
// developer may have inherited a non-dev APP_ENV from their shell or IDE.
func LoadLocalDotEnvForModulesForced(modules ...string) error {
	return loadLocalDotEnvForModules(false, modules...)
}

func loadLocalDotEnvForModules(includeSITProfile bool, modules ...string) error {
	protected := currentEnvKeys()
	seen := map[string]struct{}{}
	moduleDirs := make([]string, 0, len(modules))
	for _, module := range modules {
		module = strings.ToLower(strings.TrimSpace(module))
		if module == "" {
			continue
		}
		for _, dir := range localDotEnvModuleDirs(module) {
			moduleDirs = appendUniquePath(moduleDirs, dir)
			for _, name := range []string{".env", ".env.local"} {
				path := filepath.Join(dir, name)
				if _, ok := seen[path]; ok {
					continue
				}
				seen[path] = struct{}{}
				if err := loadDotEnvFile(path, protected); err != nil {
					return err
				}
			}
		}
	}
	if includeSITProfile && !runningUnderGoTestFunc() {
		for _, path := range localSITProfilePaths(moduleDirs) {
			if err := loadDotEnvFile(path, protected); err != nil {
				return err
			}
		}
	}
	return nil
}

// LoadLocalDotEnvForEnvKeys infers module names from env keys such as
// AUTH_DB_DSN or SCHOOL_DB_DSN and loads their local env files.
func LoadLocalDotEnvForEnvKeys(keys ...string) error {
	modules := make([]string, 0, len(keys))
	seen := map[string]struct{}{}
	for _, key := range keys {
		module := moduleNameFromEnvKey(key)
		if module == "" {
			continue
		}
		if _, ok := seen[module]; ok {
			continue
		}
		seen[module] = struct{}{}
		modules = append(modules, module)
	}
	return LoadLocalDotEnvForModules(modules...)
}

func shouldLoadLocalDotEnv() bool {
	if runningUnderGoTestFunc() {
		return false
	}
	env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	switch env {
	case "test":
		return false
	case "", "dev", "local":
		return true
	default:
		return strings.EqualFold(strings.TrimSpace(os.Getenv("EDUCATION_LOAD_DOTENV")), "true")
	}
}

func currentEnvKeys() map[string]struct{} {
	keys := map[string]struct{}{}
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			if strings.TrimSpace(value) == "" {
				continue
			}
			keys[key] = struct{}{}
		}
	}
	return keys
}

func moduleNameFromEnvKey(key string) string {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" {
		return ""
	}
	for _, suffix := range []string{"_DB_DSN", "_DATABASE_DSN", "_DSN"} {
		if strings.HasSuffix(key, suffix) {
			return strings.ToLower(strings.TrimSuffix(key, suffix))
		}
	}
	return ""
}

func localDotEnvModuleDirs(module string) []string {
	dirs := make([]string, 0, 4)
	for _, start := range localDotEnvSearchRootsFunc() {
		for dir := start; ; dir = filepath.Dir(dir) {
			candidate := filepath.Join(dir, "modules", module)
			if hasConfigEnv(candidate) {
				dirs = appendUniquePath(dirs, candidate)
			}
			if strings.EqualFold(filepath.Base(dir), module) && hasConfigEnv(dir) {
				dirs = appendUniquePath(dirs, dir)
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
		}
	}
	return dirs
}

func localSITProfilePaths(moduleDirs []string) []string {
	paths := make([]string, 0, 1)
	for _, moduleDir := range moduleDirs {
		modulesDir := filepath.Dir(moduleDir)
		if filepath.Base(modulesDir) != "modules" {
			continue
		}
		paths = appendUniquePath(paths, filepath.Join(filepath.Dir(modulesDir), "env.sit.local"))
	}
	return paths
}

func runningUnderGoTest() bool {
	return strings.HasSuffix(os.Args[0], ".test") || flag.Lookup("test.v") != nil
}

func localDotEnvSearchRoots() []string {
	roots := make([]string, 0, 2)
	if wd, err := os.Getwd(); err == nil {
		roots = appendUniquePath(roots, wd)
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		roots = appendUniquePath(roots, filepath.Dir(file))
	}
	return roots
}

func appendUniquePath(paths []string, path string) []string {
	clean := filepath.Clean(path)
	for _, existing := range paths {
		if existing == clean {
			return paths
		}
	}
	return append(paths, clean)
}

func hasConfigEnv(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "config.env.yaml"))
	return err == nil
}

func loadDotEnvFile(path string, protected map[string]struct{}) error {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		key, value, ok := parseDotEnvLine(scanner.Text())
		if !ok {
			continue
		}
		if _, exists := protected[key]; exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func parseDotEnvLine(line string) (string, string, bool) {
	line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
	key, value, ok := strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	if !validDotEnvKey(key) {
		return "", "", false
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return key, "", true
	}
	if unquoted, ok := unquoteDotEnvValue(value); ok {
		return key, unquoted, true
	}
	return key, stripInlineComment(value), true
}

func validDotEnvKey(key string) bool {
	for i, r := range key {
		if i == 0 && !(r == '_' || unicode.IsLetter(r)) {
			return false
		}
		if !(r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return false
		}
	}
	return key != ""
}

func unquoteDotEnvValue(value string) (string, bool) {
	if len(value) < 2 {
		return "", false
	}
	quote := value[0]
	if quote != '"' && quote != '\'' {
		return "", false
	}
	end := strings.LastIndexByte(value[1:], quote)
	if end < 0 {
		return "", false
	}
	raw := value[1 : end+1]
	if quote == '\'' {
		return raw, true
	}
	raw = strings.ReplaceAll(raw, `\n`, "\n")
	raw = strings.ReplaceAll(raw, `\r`, "\r")
	raw = strings.ReplaceAll(raw, `\t`, "\t")
	raw = strings.ReplaceAll(raw, `\"`, `"`)
	raw = strings.ReplaceAll(raw, `\\`, `\`)
	return raw, true
}

func stripInlineComment(value string) string {
	for i, r := range value {
		if r == '#' && (i == 0 || unicode.IsSpace(rune(value[i-1]))) {
			return strings.TrimSpace(value[:i])
		}
	}
	return value
}
