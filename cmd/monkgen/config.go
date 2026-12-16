package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/irovee/starter-base/configcontract"
)

func runConfig(args []string) error {
	if len(args) == 0 {
		return errors.New(configUsage())
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("config list", flag.ContinueOnError)
		root := fs.String("root", ".", "repository root")
		env := fs.String("env", "", "environment: dev, sit, prod")
		module := fs.String("module", "", "optional module")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		catalog, err := loadConfigCatalog(*root, *module)
		if err != nil {
			return err
		}
		return configcontract.WriteList(os.Stdout, catalog.Filter(*module, *env))
	case "validate":
		fs := flag.NewFlagSet("config validate", flag.ContinueOnError)
		root := fs.String("root", ".", "repository root")
		env := fs.String("env", "", "environment: dev, sit, prod")
		module := fs.String("module", "", "optional module")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		catalog, err := loadConfigCatalog(*root, *module)
		if err != nil {
			return err
		}
		findings := configcontract.ValidateCatalog(catalog.Filter(*module, *env))
		if *module == "" {
			coverageFindings, err := configcontract.ValidateManifestCoverage(*root)
			if err != nil {
				return err
			}
			findings = append(findings, coverageFindings...)
		}
		if err := configcontract.FindingError(findings); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, "config contract validation passed")
		return nil
	case "validate-k8s":
		fs := flag.NewFlagSet("config validate-k8s", flag.ContinueOnError)
		root := fs.String("root", ".", "repository root")
		env := fs.String("env", "", "environment: dev, sit, prod")
		module := fs.String("module", "", "optional module")
		namespace := fs.String("namespace", "services", "Kubernetes namespace")
		kubeconfig := fs.String("kubeconfig", "", "optional kubeconfig path")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		catalog, err := loadConfigCatalog(*root, *module)
		if err != nil {
			return err
		}
		filtered := catalog.Filter(*module, *env)
		state, err := loadLiveK8sState(*namespace, *kubeconfig)
		if err != nil {
			return err
		}
		findings := configcontract.ValidateK8s(filtered, *env, state)
		if err := configcontract.FindingError(findings); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, "k8s config contract validation passed")
		return nil
	case "export":
		fs := flag.NewFlagSet("config export", flag.ContinueOnError)
		root := fs.String("root", ".", "repository root")
		env := fs.String("env", "", "environment: dev, sit, prod")
		module := fs.String("module", "", "optional module")
		format := fs.String("format", "markdown", "export format: markdown")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *format != "markdown" {
			return fmt.Errorf("unsupported config export format %q", *format)
		}
		catalog, err := loadConfigCatalog(*root, *module)
		if err != nil {
			return err
		}
		return configcontract.WriteMarkdown(os.Stdout, catalog.Filter(*module, *env), *env)
	default:
		return errors.New(configUsage())
	}
}

func configUsage() string {
	return "usage: monkgen config <list|validate|validate-k8s|export> [--env dev|sit|prod] [--module name]"
}

func loadConfigCatalog(root string, module string) (configcontract.Catalog, error) {
	var modules []string
	if module != "" {
		modules = []string{module}
	}
	return configcontract.LoadCatalog(root, modules)
}

func loadLiveK8sState(namespace string, kubeconfig string) (configcontract.K8sState, error) {
	deployments, err := kubectlJSON[deploymentList](namespace, kubeconfig, "get", "deployments", "-o", "json")
	if err != nil {
		return configcontract.K8sState{}, err
	}
	secrets, err := kubectlJSON[secretList](namespace, kubeconfig, "get", "secrets", "-o", "json")
	if err != nil {
		return configcontract.K8sState{}, err
	}
	configMaps, err := kubectlJSON[configMapList](namespace, kubeconfig, "get", "configmaps", "-o", "json")
	if err != nil {
		return configcontract.K8sState{}, err
	}
	state := configcontract.K8sState{
		Deployments: map[string]configcontract.DeploymentEnv{},
		Secrets:     map[string]map[string]struct{}{},
		ConfigMaps:  map[string]map[string]struct{}{},
	}
	for _, item := range deployments.Items {
		envs := map[string]configcontract.EnvSource{}
		if len(item.Spec.Template.Spec.Containers) == 0 {
			continue
		}
		for _, env := range item.Spec.Template.Spec.Containers[0].Env {
			source := configcontract.EnvSource{}
			if env.Value != "" {
				source.Value = true
				source.Literal = env.Value
			}
			if env.ValueFrom.SecretKeyRef.Name != "" {
				source.Secret = env.ValueFrom.SecretKeyRef.Name
				source.Key = env.ValueFrom.SecretKeyRef.Key
			}
			if env.ValueFrom.ConfigMapKeyRef.Name != "" {
				source.ConfigMap = env.ValueFrom.ConfigMapKeyRef.Name
				source.Key = env.ValueFrom.ConfigMapKeyRef.Key
			}
			envs[env.Name] = source
		}
		state.Deployments[item.Metadata.Name] = configcontract.DeploymentEnv{Env: envs}
	}
	for _, item := range secrets.Items {
		state.Secrets[item.Metadata.Name] = keySet(item.Data)
	}
	for _, item := range configMaps.Items {
		state.ConfigMaps[item.Metadata.Name] = keySet(item.Data)
	}
	return state, nil
}

func kubectlJSON[T any](namespace string, kubeconfig string, args ...string) (T, error) {
	var zero T
	cmdArgs := []string{}
	if kubeconfig != "" {
		cmdArgs = append(cmdArgs, "--kubeconfig", kubeconfig)
	}
	if namespace != "" {
		cmdArgs = append(cmdArgs, "-n", namespace)
	}
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.Command("kubectl", cmdArgs...)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return zero, fmt.Errorf("kubectl %s: %s", strings.Join(args, " "), strings.TrimSpace(string(exitErr.Stderr)))
		}
		return zero, err
	}
	var decoded T
	if err := json.Unmarshal(out, &decoded); err != nil {
		return zero, err
	}
	return decoded, nil
}

func keySet[V any](values map[string]V) map[string]struct{} {
	out := map[string]struct{}{}
	for key := range values {
		out[key] = struct{}{}
	}
	return out
}

type k8sMetadata struct {
	Name string `json:"name"`
}

type deploymentList struct {
	Items []struct {
		Metadata k8sMetadata `json:"metadata"`
		Spec     struct {
			Template struct {
				Spec struct {
					Containers []struct {
						Env []struct {
							Name      string `json:"name"`
							Value     string `json:"value"`
							ValueFrom struct {
								SecretKeyRef struct {
									Name string `json:"name"`
									Key  string `json:"key"`
								} `json:"secretKeyRef"`
								ConfigMapKeyRef struct {
									Name string `json:"name"`
									Key  string `json:"key"`
								} `json:"configMapKeyRef"`
							} `json:"valueFrom"`
						} `json:"env"`
					} `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
	} `json:"items"`
}

type secretList struct {
	Items []struct {
		Metadata k8sMetadata       `json:"metadata"`
		Data     map[string]string `json:"data"`
	} `json:"items"`
}

type configMapList struct {
	Items []struct {
		Metadata k8sMetadata       `json:"metadata"`
		Data     map[string]string `json:"data"`
	} `json:"items"`
}
