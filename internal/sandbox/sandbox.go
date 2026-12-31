// Package sandbox runs JavaScript that nobody trusts. QuickJS runs it as
// WebAssembly inside this process, so the code has only its input and its output:
// no network, no files, no secrets, no clock, and no other program.
package sandbox

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const (
	maxTime   = 2 * time.Second
	maxPages  = 512 // 32 MB, because a page of WebAssembly has 64 KB.
	maxOutput = 8 << 10
	// maxPrograms is for all the users of the hub together.
	maxPrograms = 2
)

// quickjs is qjs-wasi.wasm of the version 0.19.0 of quickjs-ng, with the MIT
// license. Its checksum is bfc10fe54bea5428cc25c90284eefa06e91f48ec57c4c5c2407f838da61d4f22.
//
//go:embed quickjs.wasm
var quickjs []byte

// The reasons why the code gave no result.
var (
	ErrTime   = fmt.Errorf("the code needs more than %d seconds", maxTime/time.Second)
	ErrOutput = errors.New("the code writes too much text")
)

// CodeError is an error of the code itself, such as an unknown name.
type CodeError struct{ message string }

func (e CodeError) Error() string { return e.message }

type engine struct {
	runtime wazero.Runtime
	program wazero.CompiledModule
}

// start prepares QuickJS for the first program. This needs one second, and most
// hubs never run code.
var start = sync.OnceValues(func() (engine, error) {
	ctx := context.Background()
	runtime := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(maxPages).WithCloseOnContextDone(true))
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, runtime); err != nil {
		return engine{}, err
	}
	program, err := runtime.CompileModule(ctx, quickjs)
	return engine{runtime, program}, err
})

var places = make(chan struct{}, maxPrograms)

// Run returns what the code prints, then the value of its last line. Each input
// is a variable of the code.
func Run(ctx context.Context, code string, input map[string]string) (string, error) {
	e, err := start()
	if err != nil {
		return "", err
	}
	select {
	case places <- struct{}{}:
		defer func() { <-places }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	limited, cancel := context.WithTimeoutCause(ctx, maxTime, ErrTime)
	defer cancel()
	output, problems := &text{full: cancel}, &text{full: cancel}
	config := wazero.NewModuleConfig().WithName("").WithArgs("qjs", "-e", script(code, input)).WithStdout(output).WithStderr(problems)
	_, err = e.runtime.InstantiateModule(limited, e.program, config)
	switch {
	case output.tooLong || problems.tooLong:
		return "", ErrOutput
	case limited.Err() != nil:
		return "", context.Cause(limited)
	case err != nil:
		first, _, _ := strings.Cut(problems.String(), "\n")
		return "", CodeError{cmp.Or(first, "the code stopped before its end")}
	}
	return strings.TrimSpace(output.String()), nil
}

func script(code string, input map[string]string) string {
	var b strings.Builder
	for name, value := range input {
		fmt.Fprintf(&b, "globalThis.%s = %s;\n", name, literal(value))
	}
	fmt.Fprintf(&b, "const last = (0, eval)(%s);\n", literal(code))
	b.WriteString("if (last !== undefined) print(typeof last === 'string' ? last : JSON.stringify(last));")
	return b.String()
}

// literal writes a text as JavaScript. JSON is a part of JavaScript.
func literal(value string) string {
	out, _ := json.Marshal(value) // A text always has a form in JSON.
	return string(out)
}

// text keeps an output up to its limit, then it stops the program.
type text struct {
	bytes.Buffer
	full    func()
	tooLong bool
}

func (t *text) Write(p []byte) (int, error) {
	if t.Len()+len(p) > maxOutput {
		t.tooLong = true
		t.full()
		return 0, ErrOutput
	}
	return t.Buffer.Write(p)
}
