package containerarguments

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/tsic404/kosd/pkg/app"

	"github.com/tsic404/kos-appstore/catalogue"
)

// probeWindow is how long a container has to stay up for its arguments to count
// as accepted. A process that exits is restarted by the pod, which is the crash
// loop this check exists to catch.
const probeWindow = 10 * time.Second

// TestShippedDefinitionsRunTheirContainerArguments starts every shipped
// definition's container with the arguments the defaults render and requires it
// to still be running when the probe window closes. Structure validation cannot
// see an argument the image rejects, so an entry that would crash on install is
// refused here instead of by an operator (APPSTORE-C-24, KOSD-C-32).
func TestContainerArguments__keepEveryShippedDefinitionRunning(t *testing.T) {
	runtime := containerRuntime(t)
	definitions, err := catalogue.Definitions()
	if err != nil {
		t.Fatalf("load the shipped definitions: %v", err)
	}
	for _, definition := range definitions {
		t.Run(definition.Name, func(t *testing.T) {
			config, err := app.Resolve(definition.Spec.Config, nil)
			if err != nil {
				t.Fatalf("resolve the defaults: %v", err)
			}
			objects, err := app.Render(definition.Spec, app.RenderInput{
				Name:      "probe",
				Namespace: "probe",
				Config:    config,
			})
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			running := 0
			for _, object := range objects {
				for _, container := range containersOf(t, object) {
					image, _ := container["image"].(string)
					if image == "" {
						t.Fatalf("%s renders a container without an image", object.GetName())
					}
					runContainer(t, runtime, image, textList(container["args"]))
					running++
				}
			}
			if running == 0 {
				t.Fatalf("%s renders no container to run", definition.Name)
			}
		})
	}
}

// containersOf returns the containers a rendered object starts, from a pod
// template or from a bare pod.
func containersOf(t *testing.T, object *unstructured.Unstructured) []map[string]any {
	t.Helper()
	paths := [][]string{
		{"spec", "template", "spec", "containers"},
		{"spec", "containers"},
	}
	for _, path := range paths {
		raw, found, err := unstructured.NestedFieldNoCopy(object.Object, path...)
		if err != nil || !found {
			continue
		}
		listed, ok := raw.([]any)
		if !ok {
			continue
		}
		containers := make([]map[string]any, 0, len(listed))
		for _, item := range listed {
			if container, ok := item.(map[string]any); ok {
				containers = append(containers, container)
			}
		}
		return containers
	}
	return nil
}

// runContainer starts image with the arguments the container passes, the way a
// pod appends them to the image entrypoint, and requires it to serve until the
// probe window closes.
func runContainer(t *testing.T, runtime, image string, args []string) {
	t.Helper()
	ensureImage(t, runtime, image)
	name := fmt.Sprintf("kos-appstore-probe-%d", time.Now().UnixNano())
	defer removeContainer(runtime, name)
	ctx, cancel := context.WithTimeout(context.Background(), probeWindow)
	defer cancel()
	command := append([]string{"run", "--rm", "--name", name, image}, args...)
	output, err := exec.CommandContext(ctx, runtime, command...).CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return // still running: the image accepted the arguments
	}
	if err != nil {
		t.Fatalf("%s rejected %q instead of serving: %v\n%s", image, strings.Join(args, " "), err, output)
	}
	t.Fatalf("%s exited on its own with %q instead of serving", image, strings.Join(args, " "))
}

// ensureImage checks the image is present, pulling it only when it is not, so a
// repeated run does not depend on the registry being reachable.
func ensureImage(t *testing.T, runtime, image string) {
	t.Helper()
	if exec.Command(runtime, "image", "inspect", image).Run() == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if output, err := exec.CommandContext(ctx, runtime, "pull", image).CombinedOutput(); err != nil {
		t.Fatalf("pull %s: %v\n%s", image, err, output)
	}
}

func removeContainer(runtime, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, runtime, "rm", "-f", name).Run()
}

// containerRuntime returns the container runtime the probe uses. A host without
// one cannot execute the arguments, so the check is skipped there; CI runs it.
func containerRuntime(t *testing.T) string {
	t.Helper()
	for _, candidate := range []string{"docker", "podman"} {
		binary, err := exec.LookPath(candidate)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err = exec.CommandContext(ctx, binary, "info").Run()
		cancel()
		if err == nil {
			return binary
		}
	}
	t.Skip("no container runtime is available to execute the container arguments")
	return ""
}

// textList renders an arguments field as the strings a runtime receives.
func textList(value any) []string {
	listed, _ := value.([]any)
	texts := make([]string, 0, len(listed))
	for _, item := range listed {
		if text, ok := item.(string); ok {
			texts = append(texts, text)
		}
	}
	return texts
}
