//go:build linux

package container

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunRejectsEmptyCommand(t *testing.T) {
	if err := Run("", nil, Options{}); err == nil || !strings.Contains(err.Error(), "command cannot be empty") {
		t.Fatalf("Run(empty) error = %v, want empty-command error", err)
	}
}

func TestRunWithHooksTTYProvidesAControllingTerminal(t *testing.T) {
	var output bytes.Buffer
	resizeCalled := false
	err := RunWithHooks("/bin/sh", []string{"-c", "test -t 0 && test -t 1 && test -t 2 && stty size && printf boxr-tty-ok"},
		Options{NetworkMode: "host", TTY: true}, Hooks{
			Stdout: &output,
			OnTTYReady: func(resize func(rows, columns uint16) error) error {
				resizeCalled = true
				return resize(40, 120)
			},
		})
	if err != nil {
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
			t.Skipf("container namespaces are unavailable in this test environment: %v", err)
		}
		t.Fatalf("RunWithHooks(TTY): %v", err)
	}
	if !resizeCalled || !strings.Contains(output.String(), "40 120") {
		t.Fatalf("TTY resize was not applied; called=%v output=%q", resizeCalled, output.String())
	}
	if !strings.Contains(output.String(), "boxr-tty-ok") {
		t.Fatalf("TTY workload output = %q", output.String())
	}
}

func TestRunReportsMissingExecutableBeforeNamespaceSetup(t *testing.T) {
	err := Run("boxr-test-command-that-does-not-exist-7f19d1", nil, Options{})
	if err == nil || !strings.Contains(err.Error(), "find command") {
		t.Fatalf("Run(missing executable) error = %v, want lookup error", err)
	}
}

func TestInitRejectsMalformedInternalArguments(t *testing.T) {
	if err := Init(nil); err == nil || !strings.Contains(err.Error(), "invalid internal init arguments") {
		t.Fatalf("Init(nil) error = %v, want invalid-arguments error", err)
	}
}

func TestRunAsInitPropagatesSuccessfulExit(t *testing.T) {
	if err := runAsInit([]string{"/bin/sh", "-c", "exit 0"}, make(chan os.Signal)); err != nil {
		t.Fatalf("runAsInit(success) = %v, want nil", err)
	}
}

func TestRunAsInitPropagatesNonZeroExit(t *testing.T) {
	err := runAsInit([]string{"/bin/sh", "-c", "exit 23"}, make(chan os.Signal))
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("runAsInit(nonzero) error = %v, want *ExitError", err)
	}
	if exitErr.Code != 23 {
		t.Fatalf("exit code = %d, want 23", exitErr.Code)
	}
}

func TestRunAsInitConvertsSignalExitCode(t *testing.T) {
	err := runAsInit([]string{"/bin/sh", "-c", "kill -TERM $$"}, make(chan os.Signal))
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("runAsInit(signal) error = %v, want *ExitError", err)
	}
	if exitErr.Code != 128+int(syscall.SIGTERM) {
		t.Fatalf("signal exit code = %d, want %d", exitErr.Code, 128+int(syscall.SIGTERM))
	}
}

func TestExitErrorHasUsefulMessage(t *testing.T) {
	if got := (&ExitError{Code: 9}).Error(); got != "container command exited with status 9" {
		t.Fatalf("ExitError.Error() = %q", got)
	}
}

func TestChildProcessEnvironmentDropsHostVariablesForBuilds(t *testing.T) {
	values := childProcessEnvironment(Options{
		ClearEnv: true,
		Env:      []string{"BUILD_MODE=release", "PATH=/build/bin"},
	}, []string{"HOST_SECRET=should-not-leak", "BOXR_ADMISSION_POLICY=/etc/boxr/host-policy.json", "PATH=/host/bin", "HOME=/home/test"})
	if got, ok := testEnvironmentValue(values, "HOST_SECRET"); ok {
		t.Fatalf("host secret leaked into build environment: %q", got)
	}
	if got, ok := testEnvironmentValue(values, "PATH"); !ok || got != "/build/bin" {
		t.Fatalf("PATH = %q, present=%v", got, ok)
	}
	if got, ok := testEnvironmentValue(values, "HOME"); !ok || got != "/root" {
		t.Fatalf("HOME = %q, present=%v", got, ok)
	}
	if got, ok := testEnvironmentValue(values, "BUILD_MODE"); !ok || got != "release" {
		t.Fatalf("BUILD_MODE = %q, present=%v", got, ok)
	}
	if got, ok := testEnvironmentValue(values, "BOXR_ADMISSION_POLICY"); ok {
		t.Fatalf("host admission policy path leaked into workload environment: %q", got)
	}
}

func TestChildProcessEnvironmentAllowsExplicitAdmissionVariableOverride(t *testing.T) {
	values := childProcessEnvironment(Options{
		Env: []string{"BOXR_ADMISSION_POLICY=/workload/explicit-policy.json"},
	}, []string{"PATH=/usr/bin", "BOXR_ADMISSION_POLICY=/etc/boxr/host-policy.json"})
	if got, ok := testEnvironmentValue(values, "BOXR_ADMISSION_POLICY"); !ok || got != "/workload/explicit-policy.json" {
		t.Fatalf("explicit workload policy variable = %q, present=%v", got, ok)
	}
}

func testEnvironmentValue(values []string, key string) (string, bool) {
	for _, value := range values {
		name, content, ok := strings.Cut(value, "=")
		if ok && name == key {
			return content, true
		}
	}
	return "", false
}

func TestRunAsInitForwardsUserSignalsToWorkloadGroup(t *testing.T) {
	cases := []struct {
		name     string
		signal   syscall.Signal
		exitCode int
		trapName string
	}{
		{name: "USR1", signal: syscall.SIGUSR1, exitCode: 41, trapName: "USR1"},
		{name: "USR2", signal: syscall.SIGUSR2, exitCode: 42, trapName: "USR2"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			readyPath := filepath.Join(t.TempDir(), "ready")
			signals := make(chan os.Signal, 1)
			done := make(chan error, 1)
			script := "trap 'exit " + strconv.Itoa(test.exitCode) + "' " + test.trapName + "; : > \"$1\"; while :; do sleep 10; done"
			go func() {
				done <- runAsInit([]string{"/bin/sh", "-c", script, "boxr-signal-test", readyPath}, signals)
			}()

			deadline := time.Now().Add(2 * time.Second)
			for {
				if _, err := os.Stat(readyPath); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("workload did not reach its signal handler setup")
				}
				time.Sleep(10 * time.Millisecond)
			}
			signals <- test.signal

			select {
			case err := <-done:
				var exitErr *ExitError
				if !errors.As(err, &exitErr) || exitErr.Code != test.exitCode {
					t.Fatalf("runAsInit(%s) error = %v, want exit code %d", test.name, err, test.exitCode)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("runAsInit did not reap workload after forwarding %s", test.name)
			}
		})
	}
}

func TestDropLinuxCapabilitiesKernelPostconditionsHelper(t *testing.T) {
	if os.Getenv("BOXR_CAPABILITY_DROP_TEST_HELPER") != "1" {
		return
	}
	if err := dropLinuxCapabilities([]string{"NET_RAW"}); err != nil {
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
			t.Log("BOXR_CAPABILITY_DROP_SKIPPED: runner does not delegate CAP_SETPCAP")
			return
		}
		t.Fatalf("dropLinuxCapabilities(NET_RAW): %v", err)
	}
	state, err := readLinuxCapabilityState()
	if err != nil {
		t.Fatalf("read capability state after drop: %v", err)
	}
	if err := verifyDroppedCapabilityState(state, []string{"NET_RAW"}, false); err != nil {
		t.Fatalf("kernel capability postcondition: %v", err)
	}
}

func TestDropLinuxCapabilitiesVerifiesKernelPostconditionsInSubprocess(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^TestDropLinuxCapabilitiesKernelPostconditionsHelper$")
	command.Env = append(os.Environ(), "BOXR_CAPABILITY_DROP_TEST_HELPER=1")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("capability drop subprocess failed: %v\n%s", err, output)
	}
	if strings.Contains(string(output), "BOXR_CAPABILITY_DROP_SKIPPED") {
		t.Skipf("kernel capability-drop integration unavailable: %s", strings.TrimSpace(string(output)))
	}
	if !strings.Contains(string(output), "PASS") && !strings.Contains(string(output), "ok") {
		// The child test runner can suppress the package summary when the
		// selected test succeeds; absence of an error exit remains the signal.
		t.Logf("capability drop subprocess output: %s", strings.TrimSpace(string(output)))
	}
}

func TestRuntimeOptionsPipeEnforcesSizeLimit(t *testing.T) {
	valid := `{"name":"worker"}`
	got, err := readRuntimeOptions(strings.NewReader(valid))
	if err != nil || string(got) != valid {
		t.Fatalf("readRuntimeOptions(valid) = %q, %v", got, err)
	}
	oversized := strings.Repeat("x", maxRuntimeOptionsBytes+1)
	if _, err := readRuntimeOptions(strings.NewReader(oversized)); err == nil ||
		!strings.Contains(err.Error(), "exceed") {
		t.Fatalf("readRuntimeOptions(oversized) error = %v, want bounded-read error", err)
	}
}

func TestHelperProcessEnvironmentDoesNotExposeConfiguredSecrets(t *testing.T) {
	options := Options{Env: []string{
		"DB_PASSWORD=runtime-secret",
		"API_TOKEN=runtime-token",
		"PATH=/app/bin",
	}}
	inherited := []string{"HOST_SECRET=parent-value", "PATH=/host/bin"}
	got := helperProcessEnvironment(options, inherited)
	for _, key := range []string{"DB_PASSWORD", "API_TOKEN"} {
		if value, ok := testEnvironmentValue(got, key); ok {
			t.Errorf("runtime option %s leaked into helper environment: %q", key, value)
		}
	}
	if value, ok := testEnvironmentValue(got, "PATH"); !ok || value != "/app/bin" {
		t.Errorf("helper PATH = %q, present=%v; rootfs command lookup must honour the runtime PATH override", value, ok)
	}
	if value, ok := testEnvironmentValue(got, "HOST_SECRET"); !ok || value != "parent-value" {
		t.Errorf("non-clear helper should retain inherited host environment: %q, present=%v", value, ok)
	}

	clean := helperProcessEnvironment(Options{
		ClearEnv: true,
		Env:      []string{"DB_PASSWORD=runtime-secret", "PATH=/workload/bin"},
	}, inherited)
	if _, ok := testEnvironmentValue(clean, "HOST_SECRET"); ok {
		t.Fatal("clear-env helper retained a host environment variable")
	}
	if _, ok := testEnvironmentValue(clean, "DB_PASSWORD"); ok {
		t.Fatal("clear-env helper received a workload secret override")
	}
	if value, ok := testEnvironmentValue(clean, "PATH"); !ok || value != "/workload/bin" {
		t.Errorf("clear-env helper PATH = %q, present=%v", value, ok)
	}
}

func TestRunAsInitWithEnvPassesExplicitWorkloadEnvironment(t *testing.T) {
	err := runAsInitWithEnv(
		[]string{"/bin/sh", "-c", "test \"$BOXR_PIPE_SECRET\" = \"workload-only\""},
		make(chan os.Signal),
		[]string{"PATH=/usr/bin:/bin", "BOXR_PIPE_SECRET=workload-only"},
	)
	if err != nil {
		t.Fatalf("runAsInitWithEnv() did not pass the explicit workload environment: %v", err)
	}
}

func TestRuntimeOptionsPipeDescriptorHelper(t *testing.T) {
	if os.Getenv("BOXR_OPTIONS_PIPE_TEST_HELPER") != "1" {
		return
	}
	optionsFile := os.NewFile(4, "boxr-options-test")
	if optionsFile == nil {
		t.Fatal("runtime options descriptor 4 is unavailable")
	}
	encoded, readErr := readRuntimeOptions(optionsFile)
	closeErr := optionsFile.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatalf("read runtime options descriptor: %v", err)
	}
	var options struct {
		Name string   `json:"name"`
		Env  []string `json:"env"`
	}
	if err := json.Unmarshal(encoded, &options); err != nil {
		t.Fatalf("decode runtime options descriptor: %v", err)
	}
	if options.Name != "pipe-test" || !strings.Contains(strings.Join(options.Env, "\\n"), "PIPE_ONLY_VALUE=private") {
		t.Fatalf("runtime options payload did not arrive through fd 4")
	}
	for _, argument := range os.Args {
		if strings.Contains(argument, "PIPE_ONLY_VALUE=private") {
			t.Fatal("runtime options value appeared in helper argv")
		}
	}
	_, _ = os.Stdout.WriteString("options-fd4-ok")
}

func TestRuntimeOptionsAreDeliveredThroughInheritedDescriptorFour(t *testing.T) {
	barrier, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer barrier.Close()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()

	command := exec.Command(os.Args[0], "-test.run=^TestRuntimeOptionsPipeDescriptorHelper$")
	command.ExtraFiles = []*os.File{barrier, reader}
	command.Env = append(os.Environ(), "BOXR_OPTIONS_PIPE_TEST_HELPER=1")
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Start(); err != nil {
		t.Fatalf("start options-pipe helper: %v", err)
	}
	_ = reader.Close()
	payload := []byte(`{"name":"pipe-test","env":["PIPE_ONLY_VALUE=private"]}`)
	written, writeErr := writer.Write(payload)
	closeErr := writer.Close()
	if writeErr != nil || closeErr != nil || written != len(payload) {
		_ = command.Process.Kill()
		_ = command.Wait()
		t.Fatalf("write options pipe: written=%d/%d write=%v close=%v", written, len(payload), writeErr, closeErr)
	}
	if err := command.Wait(); err != nil {
		t.Fatalf("options-pipe helper failed: %v (output %q)", err, output.String())
	}
	if !strings.HasPrefix(output.String(), "options-fd4-ok") {
		t.Fatalf("options-pipe helper output = %q", output.String())
	}
}

func TestInheritedSecretDescriptorHelper(t *testing.T) {
	if os.Getenv("BOXR_SECRET_DESCRIPTOR_TEST_HELPER") != "1" {
		return
	}
	payloads, err := readInheritedSecrets([]SecretMount{{Name: "descriptor-test"}})
	if err != nil {
		t.Fatalf("read inherited secret descriptor: %v", err)
	}
	defer wipeSecretPayloads(payloads)
	if len(payloads) != 1 || payloads[0].Name != "descriptor-test" ||
		string(payloads[0].Data) != "descriptor-secret-value" {
		t.Fatal("inherited secret descriptor payload did not match")
	}
	_, _ = os.Stdout.WriteString("secret-fd5-ok")
}

func TestSealedSecretIsDeliveredThroughInheritedDescriptorFive(t *testing.T) {
	secret, err := createSealedSecretMemfd("descriptor-test", []byte("descriptor-secret-value"))
	if err != nil {
		t.Fatalf("create sealed secret: %v", err)
	}
	defer secret.Close()
	descriptorThree, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer descriptorThree.Close()
	descriptorFour, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer descriptorFour.Close()

	command := exec.Command(os.Args[0], "-test.run=^TestInheritedSecretDescriptorHelper$")
	command.ExtraFiles = []*os.File{descriptorThree, descriptorFour, secret}
	command.Env = append(os.Environ(), "BOXR_SECRET_DESCRIPTOR_TEST_HELPER=1")
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Run(); err != nil {
		t.Fatalf("secret descriptor helper failed: %v (output %q)", err, output.String())
	}
	if !strings.HasPrefix(output.String(), "secret-fd5-ok") {
		t.Fatalf("secret descriptor helper output = %q", output.String())
	}
}

func TestHelperProcessEnvironmentDoesNotExposeHostAdmissionPolicy(t *testing.T) {
	environment := helperProcessEnvironment(Options{}, []string{
		"PATH=/usr/bin",
		"BOXR_ADMISSION_POLICY=/etc/boxr/admission.json",
		"KEEP_ME=present",
	})
	if _, ok := testEnvironmentValue(environment, "BOXR_ADMISSION_POLICY"); ok {
		t.Fatalf("host admission policy path leaked into helper environment: %#v", environment)
	}
	if value, ok := testEnvironmentValue(environment, "KEEP_ME"); !ok || value != "present" {
		t.Fatalf("unrelated host environment was not preserved: value=%q present=%v", value, ok)
	}
}

func TestRunWithSealedSecretsRetainsCallerDescriptorsForRestartAttempts(t *testing.T) {
	secret, err := createSealedSecretMemfd("restart-token", []byte("restart-token-value"))
	if err != nil {
		t.Fatalf("create sealed secret: %v", err)
	}
	defer secret.Close()
	options := Options{
		RootFS:       t.TempDir(),
		SecretMounts: []SecretMount{{Name: "restart-token"}},
	}
	files := []*os.File{secret}

	// A failed first attempt must not consume the caller-owned descriptor;
	// the detached supervisor may need the same sealed snapshot for the next
	// attempt when an on-failure/always restart policy applies.
	err = RunWithSealedSecrets("", nil, options, files, Hooks{})
	if err == nil || !strings.Contains(err.Error(), "command cannot be empty") {
		t.Fatalf("empty command error = %v", err)
	}
	if _, err := secret.Stat(); err != nil {
		t.Fatalf("caller-owned sealed descriptor was closed after failed attempt: %v", err)
	}
	if err := ValidateSealedSecretFiles(options.SecretMounts, files); err != nil {
		t.Fatalf("same sealed descriptor cannot be reused for the next attempt: %v", err)
	}
}
