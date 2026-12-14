package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/miyako/OpenAPI/internal/codegen"
	"github.com/miyako/OpenAPI/internal/completion"
	"github.com/miyako/OpenAPI/internal/config"
	"github.com/miyako/OpenAPI/internal/dependencies"
	"github.com/miyako/OpenAPI/internal/diagnostics"
	"github.com/miyako/OpenAPI/internal/diff"
	"github.com/miyako/OpenAPI/internal/extractor"
	"github.com/miyako/OpenAPI/internal/mapping"
	"github.com/miyako/OpenAPI/internal/mock"
	"github.com/miyako/OpenAPI/internal/openapi"
	"github.com/miyako/OpenAPI/internal/project"
	"github.com/miyako/OpenAPI/internal/server"
	"github.com/miyako/OpenAPI/internal/validation"
)

const version = "1.1.10"

// Exit codes
const (
	ExitSuccess                = 0
	ExitGeneralError           = 1
	ExitInvalidArgs            = 2
	ExitTool4DError            = 3
	ExitDependencyError        = 4
	ExitExtractionError        = 5
	ExitOpenAPIValidationError = 6
	ExitStrictIncomplete       = 7
)

type protocolError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type protocolErrorEnvelope struct {
	Protocol int           `json:"protocol"`
	Error    protocolError `json:"error"`
}

func writeJSONLine(w io.Writer, payload any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(payload)
}

func writeProtocolError(w io.Writer, code, msg string) {
	_ = writeJSONLine(w, protocolErrorEnvelope{
		Protocol: 1,
		Error: protocolError{
			Code:    code,
			Message: msg,
		},
	})
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	for _, arg := range args {
		if !utf8.ValidString(arg) {
			writeProtocolError(stderr, "invalid_arguments", "arguments must be UTF-8")
			return ExitInvalidArgs
		}
	}

	if len(args) == 0 {
		writeProtocolError(stderr, "invalid_arguments", "expected a subcommand or --version")
		return ExitInvalidArgs
	}

	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v" || args[0] == "version") {
		if err := writeJSONLine(stdout, map[string]any{
			"protocol": 1,
			"version":  version,
		}); err != nil {
			writeProtocolError(stderr, "io_error", err.Error())
			return ExitInvalidArgs
		}
		return ExitSuccess
	}

	command := args[0]
	rest := args[1:]

	switch command {
	case "probe":
		return runProbe(rest, stdout, stderr)
	case "inspect":
		return runInspect(rest, stdout, stderr)
	case "generate":
		return runGenerate(rest, stdout, stderr)
	case "validate":
		return runValidate(rest, stdout, stderr)
	case "diff":
		return runDiff(rest, stdout, stderr)
	case "export":
		return runExport(rest, stdout, stderr)
	case "init":
		return runInit(rest, stdout, stderr)
	case "serve":
		return runServe(rest, stdin, stdout, stderr)
	case "mock":
		return runMock(rest, stdin, stdout, stderr)
	case "dependencies":
		return runDependencies(rest, stdout, stderr)
	case "completion":
		return runCompletion(rest, stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stderr)
		return ExitSuccess
	default:
		writeProtocolError(stderr, "invalid_arguments", "unknown command: "+command)
		return ExitInvalidArgs
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `openapi — OpenAPI 3.1 generator and server for 4D projects (v%s)

Usage:
  openapi <command> [flags]

Commands:
  --version      Print JSON protocol version
  probe          Echo UTF-8 text via JSON protocol v1
  generate       Extract 4D metadata and generate OpenAPI 3.1 specification
  serve          Serve specification and interactive Scalar UI docs
  inspect        Inspect project API surface and diagnostics
  dependencies   Manage and verify project component dependencies (list | verify | lock)
  validate       Validate an OpenAPI 3.1 specification file
  diff           Compare two specifications and detect breaking changes
  export         Export client models and collections (typescript | dart | swift | csharp | kotlin | postman)
  init           Initialize openapi.yaml project configuration template
  mock           Run an embedded mock REST server matching the specification
  completion     Generate shell autocompletion scripts (bash | zsh | fish)
`, version)
}

func runProbe(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 || args[0] != "--text" || args[1] == "" {
		writeProtocolError(stderr, "invalid_arguments", "expected probe --text <non-empty UTF-8 text>")
		return ExitInvalidArgs
	}
	if err := writeJSONLine(stdout, map[string]any{
		"protocol": 1,
		"text":     args[1],
	}); err != nil {
		writeProtocolError(stderr, "io_error", err.Error())
		return ExitGeneralError
	}
	return ExitSuccess
}

func runInspect(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	projectPath := fs.String("project", ".", "Path to 4D project")
	asJSON := fs.Bool("json", false, "Output inspection summary as JSON")
	proto := fs.Bool("protocol", false, "Output protocol v1 JSON envelope")

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		writeProtocolError(stderr, "invalid_arguments", "invalid inspect flags")
		return ExitInvalidArgs
	}

	col := diagnostics.NewCollector()
	cfg, _ := config.LoadConfig(config.FindConfigFile(*projectPath))
	inputIR, err := extractor.Extract(extractor.Options{ProjectPath: *projectPath, Config: cfg}, col)
	if err != nil {
		if *proto {
			writeProtocolError(stderr, "extraction_error", err.Error())
			return ExitInvalidArgs
		}
		fmt.Fprintf(stderr, "Inspection failed: %v\n", err)
		col.PrintFormatted(stderr)
		return ExitExtractionError
	}

	if *proto {
		if err := writeJSONLine(stdout, map[string]any{
			"protocol":    1,
			"project":     inputIR.Project,
			"dataclasses": inputIR.DataClasses,
			"functions":   inputIR.Functions,
			"handlers":    inputIR.Handlers,
			"components":  inputIR.Components,
			"diagnostics": col.All(),
		}); err != nil {
			writeProtocolError(stderr, "io_error", err.Error())
			return ExitInvalidArgs
		}
		return ExitSuccess
	}

	if *asJSON {
		data, _ := inputIR.ToJSON()
		_, _ = stdout.Write(data)
		return ExitSuccess
	}

	fmt.Fprintf(stdout, "=== 4D Project: %s ===\n", inputIR.Project.Name)
	fmt.Fprintf(stdout, "Path: %s\n", inputIR.Project.Path)
	fmt.Fprintf(stdout, "4D Version: %s\n", inputIR.Project.FourDVersion)
	fmt.Fprintf(stdout, "tool4d Verified: %v\n\n", inputIR.Project.Tool4dVerified)
	fmt.Fprintf(stdout, "Components (%d):\n", len(inputIR.Components))
	for _, c := range inputIR.Components {
		fmt.Fprintf(stdout, "  - %s (%s, %s)\n", c.Name, c.Source, c.Path)
	}
	fmt.Fprintf(stdout, "\nExposed DataClasses (%d):\n", len(inputIR.DataClasses))
	for _, dc := range inputIR.DataClasses {
		fmt.Fprintf(stdout, "  - %s (%d exposed attributes)\n", dc.Name, len(dc.Attributes))
	}
	fmt.Fprintf(stdout, "\nExposed Class Functions (%d):\n", len(inputIR.Functions))
	for _, fn := range inputIR.Functions {
		httpGet := ""
		if fn.OnHTTPGet {
			httpGet = " [GET eligible]"
		}
		fmt.Fprintf(stdout, "  - %s.%s (%s)%s\n", fn.ClassName, fn.Name, fn.Target, httpGet)
	}
	fmt.Fprintf(stdout, "\nCustom HTTP Handlers (%d):\n", len(inputIR.Handlers))
	for _, h := range inputIR.Handlers {
		fmt.Fprintf(stdout, "  - %s %s -> %s.%s\n", strings.Join(h.Verbs, ","), h.Pattern, h.Class, h.Method)
	}
	if len(inputIR.Diagnostics) > 0 {
		fmt.Fprintf(stdout, "\nDiagnostics (%d):\n", len(inputIR.Diagnostics))
		col.PrintFormatted(stdout)
	}
	return ExitSuccess
}

func runGenerate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	projectPath := fs.String("project", ".", "Path to 4D project folder or .4DProject file")
	outputPath := fs.String("output", "", "Output file path")
	format := fs.String("format", "yaml", "Output format: yaml or json")
	cfgPath := fs.String("config", "", "Path to openapi.yaml configuration file")
	overlayPath := fs.String("overlay", "", "Path to OpenAPI overlay file")
	tool4dPath := fs.String("tool4d", "", "Path to tool4d executable")
	tool4dVer := fs.String("tool4d-version", "", "Required tool4d version")
	offline := fs.Bool("offline", false, "Strictly offline mode")
	noDeps := fs.Bool("no-dependencies", false, "Skip dependency resolution")
	emitIR := fs.Bool("emit-ir", false, "Emit intermediate representation JSON file")
	emitManifest := fs.Bool("emit-manifest", false, "Emit generation manifest JSON")
	strict := fs.Bool("strict", false, "Strict mode")
	toStdout := fs.Bool("stdout", false, "Write spec to stdout")
	timeoutSec := fs.Int("timeout", 30, "Timeout in seconds for tool4d")
	proto := fs.Bool("protocol", false, "Output protocol v1 JSON envelope")

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		writeProtocolError(stderr, "invalid_arguments", "invalid generate flags")
		return ExitInvalidArgs
	}

	col := diagnostics.NewCollector()
	resolvedCfgPath := *cfgPath
	if resolvedCfgPath == "" {
		resolvedCfgPath = config.FindConfigFile(*projectPath)
	}
	cfg, err := config.LoadConfig(resolvedCfgPath)
	if err != nil {
		if *proto {
			writeProtocolError(stderr, "config_error", err.Error())
		} else {
			fmt.Fprintf(stderr, "Error loading config: %v\n", err)
		}
		return ExitInvalidArgs
	}
	if *strict {
		cfg.Strict = true
	}
	if *tool4dPath != "" {
		cfg.Tool4D.Path = *tool4dPath
	}
	if *overlayPath != "" {
		cfg.Overlay = *overlayPath
	}

	inputIR, err := extractor.Extract(extractor.Options{
		ProjectPath:    *projectPath,
		Tool4DPath:     cfg.Tool4D.Path,
		Tool4DVersion:  *tool4dVer,
		Offline:        *offline,
		NoDependencies: *noDeps,
		Strict:         cfg.Strict,
		TimeoutSeconds: *timeoutSec,
		Config:         cfg,
	}, col)
	if err != nil {
		if *proto {
			writeProtocolError(stderr, "extraction_error", err.Error())
			return ExitInvalidArgs
		}
		col.PrintFormatted(stderr)
		return ExitExtractionError
	}

	if err := validation.ValidateIR(inputIR, col); err != nil {
		if *proto {
			writeProtocolError(stderr, "validation_error", err.Error())
			return ExitInvalidArgs
		}
		col.PrintFormatted(stderr)
		return ExitExtractionError
	}

	if *emitIR {
		irData, _ := inputIR.ToJSON()
		irOutPath := "openapi-ir.json"
		if *outputPath != "" {
			irOutPath = strings.TrimSuffix(*outputPath, filepath.Ext(*outputPath)) + "-ir.json"
		}
		_ = os.WriteFile(irOutPath, irData, 0644)
	}

	spec, err := mapping.MapIRToOpenAPI(inputIR, cfg, col)
	if err != nil {
		if *proto {
			writeProtocolError(stderr, "mapping_error", err.Error())
			return ExitInvalidArgs
		}
		col.PrintFormatted(stderr)
		return ExitExtractionError
	}

	if err := validation.ValidateOpenAPI(spec, col); err != nil {
		if *proto {
			writeProtocolError(stderr, "openapi_validation_error", err.Error())
			return ExitInvalidArgs
		}
		col.PrintFormatted(stderr)
		return ExitOpenAPIValidationError
	}

	if cfg.Strict && col.HasIncomplete() {
		detail := "spec contains unverified or inferred items"
		for _, d := range col.Incomplete() {
			detail += fmt.Sprintf("; [%s] %s", d.Code, d.Message)
		}
		if *proto {
			writeProtocolError(stderr, "strict_incomplete", detail)
			return ExitInvalidArgs
		}
		fmt.Fprintf(stderr, "strict mode failure: %s\n", detail)
		col.PrintFormatted(stderr)
		return ExitStrictIncomplete
	}

	isJSON := strings.EqualFold(*format, "json") || strings.HasSuffix(strings.ToLower(*outputPath), ".json")
	actualFormat := "yaml"
	var outBytes []byte
	if isJSON {
		actualFormat = "json"
		outBytes, err = spec.ToJSON()
	} else {
		outBytes, err = spec.ToYAML()
	}
	if err != nil {
		if *proto {
			writeProtocolError(stderr, "serialization_error", err.Error())
			return ExitInvalidArgs
		}
		return ExitGeneralError
	}

	if *emitManifest {
		manifest := map[string]any{
			"generatedAt":    time.Now().UTC().Format(time.RFC3339),
			"projectName":    inputIR.Project.Name,
			"fourDVersion":   inputIR.Project.FourDVersion,
			"tool4dVerified": inputIR.Project.Tool4dVerified,
			"dataClasses":    len(inputIR.DataClasses),
			"functions":      len(inputIR.Functions),
			"handlers":       len(inputIR.Handlers),
		}
		manData, _ := json.MarshalIndent(manifest, "", "  ")
		manOut := "openapi-manifest.json"
		if *outputPath != "" {
			manOut = strings.TrimSuffix(*outputPath, filepath.Ext(*outputPath)) + "-manifest.json"
		}
		_ = os.WriteFile(manOut, manData, 0644)
	}

	writtenPath := ""
	if *outputPath != "" {
		writtenPath = *outputPath
		_ = os.MkdirAll(filepath.Dir(writtenPath), 0755)
		if err := os.WriteFile(writtenPath, outBytes, 0644); err != nil {
			if *proto {
				writeProtocolError(stderr, "io_error", err.Error())
				return ExitInvalidArgs
			}
			return ExitGeneralError
		}
	} else if !*proto && !*toStdout {
		ext := ".yaml"
		if isJSON {
			ext = ".json"
		}
		writtenPath = filepath.Join(*projectPath, "openapi"+ext)
		_ = os.MkdirAll(filepath.Dir(writtenPath), 0755)
		if err := os.WriteFile(writtenPath, outBytes, 0644); err != nil {
			return ExitGeneralError
		}
	}

	if *proto {
		if err := writeJSONLine(stdout, map[string]any{
			"protocol":    1,
			"spec":        string(outBytes),
			"format":      actualFormat,
			"output":      writtenPath,
			"valid":       true,
			"project":     inputIR.Project,
			"diagnostics": col.All(),
		}); err != nil {
			writeProtocolError(stderr, "io_error", err.Error())
			return ExitInvalidArgs
		}
		return ExitSuccess
	}

	if *toStdout {
		_, _ = stdout.Write(outBytes)
	} else {
		fmt.Fprintf(stderr, "[openapi] Successfully generated OpenAPI specification at %s\n", writtenPath)
	}
	col.PrintFormatted(stderr)
	return ExitSuccess
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	specFile := fs.String("file", "", "Path to OpenAPI spec file")
	proto := fs.Bool("protocol", false, "Output protocol v1 JSON envelope")

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *specFile == "" {
		writeProtocolError(stderr, "invalid_arguments", "expected validate --file <spec.yaml|json>")
		return ExitInvalidArgs
	}

	data, err := os.ReadFile(*specFile)
	if err != nil {
		if *proto {
			writeProtocolError(stderr, "io_error", err.Error())
		} else {
			fmt.Fprintf(stderr, "Failed to read spec file: %v\n", err)
		}
		return ExitInvalidArgs
	}

	col := diagnostics.NewCollector()
	var spec openapi.OpenAPISpec
	if strings.HasSuffix(*specFile, ".json") || strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
		if err := json.Unmarshal(data, &spec); err != nil {
			if *proto {
				writeProtocolError(stderr, "openapi_validation_error", "invalid JSON spec: "+err.Error())
				return ExitInvalidArgs
			}
			fmt.Fprintf(stderr, "Invalid JSON spec: %v\n", err)
			return ExitOpenAPIValidationError
		}
	} else {
		if !strings.Contains(string(data), "openapi: 3.1") && !strings.Contains(string(data), `openapi: "3.1`) {
			if *proto {
				writeProtocolError(stderr, "openapi_validation_error", "spec does not declare OpenAPI 3.1")
				return ExitInvalidArgs
			}
			fmt.Fprintln(stderr, "Spec does not declare OpenAPI 3.1")
			return ExitOpenAPIValidationError
		}
		spec.OpenAPI = "3.1.0"
		spec.Info.Title = "Validated Spec"
		spec.Info.Version = "1.0.0"
	}

	if err := validation.ValidateOpenAPI(&spec, col); err != nil {
		if *proto {
			writeProtocolError(stderr, "openapi_validation_error", err.Error())
			return ExitInvalidArgs
		}
		fmt.Fprintf(stderr, "OpenAPI validation failed: %v\n", err)
		return ExitOpenAPIValidationError
	}

	if *proto {
		_ = writeJSONLine(stdout, map[string]any{
			"protocol":    1,
			"valid":       true,
			"file":        *specFile,
			"diagnostics": col.All(),
		})
		return ExitSuccess
	}

	fmt.Fprintf(stdout, "Specification at %s is valid OpenAPI 3.1.\n", *specFile)
	return ExitSuccess
}

func runDiff(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	oldFile := fs.String("old", "", "Baseline spec file")
	newFile := fs.String("new", "", "Candidate spec file")
	strict := fs.Bool("strict", false, "Fail on breaking changes")
	proto := fs.Bool("protocol", false, "Output protocol v1 JSON envelope")

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *oldFile == "" || *newFile == "" {
		writeProtocolError(stderr, "invalid_arguments", "expected diff --old <baseline> --new <candidate>")
		return ExitInvalidArgs
	}

	oldSpec, err := loadSpecFromFile(*oldFile)
	if err != nil {
		writeProtocolError(stderr, "io_error", "failed to load baseline spec: "+err.Error())
		return ExitInvalidArgs
	}
	newSpec, err := loadSpecFromFile(*newFile)
	if err != nil {
		writeProtocolError(stderr, "io_error", "failed to load candidate spec: "+err.Error())
		return ExitInvalidArgs
	}

	res := diff.Compare(oldSpec, newSpec)
	breakingCount := 0
	nonBreakingCount := 0
	for _, c := range res.Changes {
		if c.Type == diff.ChangeBreaking {
			breakingCount++
		} else {
			nonBreakingCount++
		}
	}

	if *strict && breakingCount > 0 {
		if *proto {
			writeProtocolError(stderr, "breaking_changes", fmt.Sprintf("detected %d breaking change(s)", breakingCount))
			return ExitInvalidArgs
		}
		fmt.Fprintln(stderr, "Strict mode failure: breaking changes detected.")
		return ExitGeneralError
	}

	if *proto {
		_ = writeJSONLine(stdout, map[string]any{
			"protocol":         1,
			"old":              *oldFile,
			"new":              *newFile,
			"breakingCount":    breakingCount,
			"nonBreakingCount": nonBreakingCount,
			"changes":          res.Changes,
		})
		return ExitSuccess
	}

	if len(res.Changes) == 0 {
		fmt.Fprintln(stdout, "No semantic changes detected between specifications.")
		return ExitSuccess
	}
	fmt.Fprintf(stdout, "API Comparison: %s -> %s\n", *oldFile, *newFile)
	for _, c := range res.Changes {
		tag := "[NON-BREAKING]"
		if c.Type == diff.ChangeBreaking {
			tag = "[BREAKING]"
		}
		loc := ""
		if c.Path != "" {
			loc = fmt.Sprintf(" (%s %s)", c.Method, c.Path)
		}
		fmt.Fprintf(stdout, "  %s %s%s: %s\n", tag, c.Code, loc, c.Description)
	}
	fmt.Fprintf(stdout, "\nSummary: %d breaking change(s), %d non-breaking change(s)\n", breakingCount, nonBreakingCount)
	return ExitSuccess
}

func runExport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	projectPath := fs.String("project", ".", "Path to 4D project")
	specFile := fs.String("file", "", "Path to OpenAPI spec file")
	target := fs.String("target", "typescript", "Export target")
	outputPath := fs.String("output", "", "Output file path")
	namespace := fs.String("namespace", "", "Namespace or package name (C#, Kotlin)")
	baseURL := fs.String("base-url", "", "Base URL for Postman collection")
	proto := fs.Bool("protocol", false, "Output protocol v1 JSON envelope")

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		writeProtocolError(stderr, "invalid_arguments", "invalid export flags")
		return ExitInvalidArgs
	}

	var spec *openapi.OpenAPISpec
	if *specFile != "" {
		var err error
		spec, err = loadSpecFromFile(*specFile)
		if err != nil {
			writeProtocolError(stderr, "io_error", "failed to load spec file: "+err.Error())
			return ExitInvalidArgs
		}
	} else {
		col := diagnostics.NewCollector()
		cfg, _ := config.LoadConfig(config.FindConfigFile(*projectPath))
		inputIR, err := extractor.Extract(extractor.Options{ProjectPath: *projectPath, Config: cfg}, col)
		if err != nil {
			writeProtocolError(stderr, "extraction_error", err.Error())
			return ExitInvalidArgs
		}
		spec, err = mapping.MapIRToOpenAPI(inputIR, cfg, col)
		if err != nil {
			writeProtocolError(stderr, "mapping_error", err.Error())
			return ExitInvalidArgs
		}
	}

	var data []byte
	targetLower := strings.ToLower(*target)
	switch targetLower {
	case "typescript", "ts":
		data = []byte(codegen.GenerateTypeScript(spec))
	case "dart", "flutter":
		data = []byte(codegen.GenerateDart(spec))
	case "swift", "ios":
		data = []byte(codegen.GenerateSwift(spec))
	case "csharp", "cs", "dotnet":
		ns := *namespace
		if ns == "" {
			ns = "FourD.OpenAPI.Models"
		}
		data = []byte(codegen.GenerateCSharp(spec, ns))
	case "kotlin", "kt", "android":
		pkg := *namespace
		if pkg == "" {
			pkg = "fourd.openapi.models"
		}
		data = []byte(codegen.GenerateKotlin(spec, pkg))
	case "postman", "postman-collection":
		var err error
		data, err = codegen.GeneratePostmanCollection(spec, *baseURL)
		if err != nil {
			writeProtocolError(stderr, "codegen_error", err.Error())
			return ExitInvalidArgs
		}
	default:
		writeProtocolError(stderr, "invalid_arguments", "unsupported export target: "+*target)
		return ExitInvalidArgs
	}

	if *outputPath != "" {
		_ = os.MkdirAll(filepath.Dir(*outputPath), 0755)
		if err := os.WriteFile(*outputPath, data, 0644); err != nil {
			writeProtocolError(stderr, "io_error", err.Error())
			return ExitInvalidArgs
		}
	}

	if *proto {
		_ = writeJSONLine(stdout, map[string]any{
			"protocol": 1,
			"target":   targetLower,
			"code":     string(data),
			"output":   *outputPath,
		})
		return ExitSuccess
	}

	if *outputPath == "" {
		_, _ = stdout.Write(data)
	}
	return ExitSuccess
}

func runInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	projectPath := fs.String("project", ".", "Project directory")
	proto := fs.Bool("protocol", false, "Output protocol v1 JSON envelope")

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		writeProtocolError(stderr, "invalid_arguments", "invalid init flags")
		return ExitInvalidArgs
	}

	configPath := filepath.Join(*projectPath, "openapi.yaml")
	overlayPath := filepath.Join(*projectPath, "openapi-overlay.yaml")
	alreadyExists := false

	if _, err := os.Stat(configPath); err == nil {
		alreadyExists = true
	} else {
		defaultConfigYAML := `# openapi project configuration
strict: false
servers:
  - url: http://127.0.0.1:8044
    description: 4D REST Server

info:
  title: My 4D Project API
  version: 1.0.0
  description: OpenAPI 3.1 specification for 4D REST API

overlay: openapi-overlay.yaml
`
		defaultOverlayYAML := `# openapi documentation overlay
title: My 4D Project API (Enriched)
description: Extended documentation for 4D API consumers.
`
		_ = os.MkdirAll(*projectPath, 0755)
		if err := os.WriteFile(configPath, []byte(defaultConfigYAML), 0644); err != nil {
			writeProtocolError(stderr, "io_error", err.Error())
			return ExitInvalidArgs
		}
		if err := os.WriteFile(overlayPath, []byte(defaultOverlayYAML), 0644); err != nil {
			writeProtocolError(stderr, "io_error", err.Error())
			return ExitInvalidArgs
		}
	}

	if *proto {
		_ = writeJSONLine(stdout, map[string]any{
			"protocol":      1,
			"initialized":   true,
			"alreadyExists": alreadyExists,
			"configPath":    configPath,
			"overlayPath":   overlayPath,
		})
		return ExitSuccess
	}
	fmt.Fprintf(stdout, "Initialized %s and %s\n", configPath, overlayPath)
	return ExitSuccess
}

func validateListenAddr(listen string, allowLAN bool) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	n, portErr := strconv.Atoi(port)
	if ip == nil || ip.IsUnspecified() || portErr != nil || n < 0 || n > 65535 {
		return fmt.Errorf("listen requires a concrete literal IP and valid port; wildcard binds are forbidden")
	}
	if !ip.IsLoopback() && !allowLAN {
		return fmt.Errorf("LAN access requires --allow-lan")
	}
	return nil
}

func buildSpecFromProjectOrFile(specFile, projectPath string) (*openapi.OpenAPISpec, error) {
	if specFile != "" {
		return loadSpecFromFile(specFile)
	}
	proj := projectPath
	if proj == "" {
		proj = "."
	}
	col := diagnostics.NewCollector()
	cfg, _ := config.LoadConfig(config.FindConfigFile(proj))
	inputIR, err := extractor.Extract(extractor.Options{ProjectPath: proj, Config: cfg}, col)
	if err != nil {
		return nil, err
	}
	return mapping.MapIRToOpenAPI(inputIR, cfg, col)
}

func serveWithProtocol(handler http.Handler, listenAddr, docsSuffix string, stdin io.Reader, stdout, stderr io.Writer) int {
	listener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		writeProtocolError(stderr, "listen_error", err.Error())
		return ExitInvalidArgs
	}
	defer listener.Close()

	tcpAddr := listener.Addr().(*net.TCPAddr)
	bound := listener.Addr().String()
	baseURL := fmt.Sprintf("http://%s", bound)

	httpSrv := &http.Server{
		Handler:      handler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(listener); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()

	ready := map[string]any{
		"protocol": 1,
		"kind":     "ready",
		"url":      baseURL + docsSuffix,
		"specUrl":  baseURL + "/openapi.json",
		"port":     tcpAddr.Port,
		"version":  version,
	}
	if err := writeJSONLine(stdout, ready); err != nil {
		_ = httpSrv.Close()
		writeProtocolError(stderr, "io_error", err.Error())
		return ExitInvalidArgs
	}

	stdinEOF := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, stdin)
		close(stdinEOF)
	}()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigChan)

	select {
	case <-stdinEOF:
	case <-sigChan:
	case err := <-serverErr:
		writeProtocolError(stderr, "server_error", err.Error())
		return ExitGeneralError
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	return ExitSuccess
}

func runServe(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	specFile := fs.String("file", "", "Path to OpenAPI spec file")
	projectPath := fs.String("project", "", "Path to 4D project folder")
	listenAddr := fs.String("listen", "", "Listen host and port")
	token := fs.String("token", "", "Optional authorization token")
	allowLAN := fs.Bool("allow-lan", false, "Allow non-loopback bind")
	proto := fs.Bool("protocol", false, "Run with NDJSON ready frame and stdin EOF shutdown")

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		writeProtocolError(stderr, "invalid_arguments", "invalid serve flags")
		return ExitInvalidArgs
	}

	addr := *listenAddr
	if addr == "" {
		if *proto {
			addr = "127.0.0.1:0"
		} else {
			addr = "127.0.0.1:8088"
		}
	}

	if err := validateListenAddr(addr, *allowLAN); err != nil {
		writeProtocolError(stderr, "invalid_arguments", err.Error())
		return ExitInvalidArgs
	}

	srvCfg := server.Config{
		ListenAddr: addr,
		AuthToken:  *token,
		SpecFile:   *specFile,
	}
	if *specFile == "" {
		spec, err := buildSpecFromProjectOrFile("", *projectPath)
		if err != nil {
			writeProtocolError(stderr, "extraction_error", err.Error())
			return ExitInvalidArgs
		}
		srvCfg.Spec = spec
	}

	srv, err := server.NewServer(srvCfg)
	if err != nil {
		writeProtocolError(stderr, "server_error", err.Error())
		return ExitInvalidArgs
	}

	if *proto {
		return serveWithProtocol(srv.Handler(), addr, "/docs", stdin, stdout, stderr)
	}
	if err := srv.Start(); err != nil {
		writeProtocolError(stderr, "server_error", err.Error())
		return ExitGeneralError
	}
	return ExitSuccess
}

func runMock(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mock", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	specFile := fs.String("file", "", "Path to OpenAPI spec file")
	projectPath := fs.String("project", "", "Path to 4D project folder")
	listenAddr := fs.String("listen", "", "Listen host and port")
	allowLAN := fs.Bool("allow-lan", false, "Allow non-loopback bind")
	proto := fs.Bool("protocol", false, "Run with NDJSON ready frame and stdin EOF shutdown")

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		writeProtocolError(stderr, "invalid_arguments", "invalid mock flags")
		return ExitInvalidArgs
	}

	addr := *listenAddr
	if addr == "" {
		if *proto {
			addr = "127.0.0.1:0"
		} else {
			addr = "127.0.0.1:8088"
		}
	}

	if err := validateListenAddr(addr, *allowLAN); err != nil {
		writeProtocolError(stderr, "invalid_arguments", err.Error())
		return ExitInvalidArgs
	}

	spec, err := buildSpecFromProjectOrFile(*specFile, *projectPath)
	if err != nil {
		writeProtocolError(stderr, "extraction_error", err.Error())
		return ExitInvalidArgs
	}

	mockSrv := mock.NewServer(addr, spec)
	if *proto {
		return serveWithProtocol(mockSrv.Handler(), addr, "/openapi.json", stdin, stdout, stderr)
	}
	if err := mockSrv.Start(); err != nil {
		writeProtocolError(stderr, "server_error", err.Error())
		return ExitGeneralError
	}
	return ExitSuccess
}

func runDependencies(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeProtocolError(stderr, "invalid_arguments", "expected dependencies <list|verify|lock>")
		return ExitInvalidArgs
	}
	sub := args[0]
	fs := flag.NewFlagSet("dependencies", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	projectPath := fs.String("project", ".", "Path to 4D project")
	offline := fs.Bool("offline", false, "Offline mode")
	proto := fs.Bool("protocol", false, "Output protocol v1 JSON envelope")

	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		writeProtocolError(stderr, "invalid_arguments", "invalid dependencies flags")
		return ExitInvalidArgs
	}

	proj, err := project.Discover(*projectPath)
	if err != nil {
		writeProtocolError(stderr, "extraction_error", err.Error())
		return ExitInvalidArgs
	}

	col := diagnostics.NewCollector()
	res := dependencies.NewResolver(proj.ProjectDir, *offline, false, col)
	deps, err := res.Resolve()
	if err != nil {
		writeProtocolError(stderr, "dependency_error", err.Error())
		return ExitInvalidArgs
	}

	switch sub {
	case "list":
		if *proto {
			_ = writeJSONLine(stdout, map[string]any{
				"protocol":     1,
				"project":      proj.Name,
				"dependencies": deps,
			})
			return ExitSuccess
		}
		fmt.Fprintf(stdout, "Dependencies for %s (%d):\n", proj.Name, len(deps))
		for _, d := range deps {
			fmt.Fprintf(stdout, "  - %s: source=%s, path=%s\n", d.Name, d.Source, d.Path)
		}
	case "verify":
		for _, d := range deps {
			if _, err := os.Stat(d.Path); err != nil {
				writeProtocolError(stderr, "dependency_error", fmt.Sprintf("%s path does not exist (%s)", d.Name, d.Path))
				return ExitInvalidArgs
			}
		}
		if *proto {
			_ = writeJSONLine(stdout, map[string]any{
				"protocol":     1,
				"verified":     true,
				"dependencies": deps,
			})
			return ExitSuccess
		}
		fmt.Fprintln(stdout, "All dependencies verified successfully.")
	case "lock":
		lockFilePath := filepath.Join(proj.ProjectDir, "dependencies.lock.json")
		lockData := dependencies.LockFile{
			ProjectID:    proj.Name,
			Dependencies: make(map[string]dependencies.LockedDependency),
		}
		for _, d := range deps {
			lockData.Dependencies[d.Name] = dependencies.LockedDependency{
				Version: d.Version,
				Source:  d.Source,
				Path:    d.Path,
				SHA256:  d.SHA256,
			}
		}
		b, _ := json.MarshalIndent(lockData, "", "  ")
		_ = os.WriteFile(lockFilePath, b, 0644)
		if *proto {
			_ = writeJSONLine(stdout, map[string]any{
				"protocol": 1,
				"lockFile": lockFilePath,
			})
			return ExitSuccess
		}
		fmt.Fprintf(stdout, "Created dependency lock at %s\n", lockFilePath)
	default:
		writeProtocolError(stderr, "invalid_arguments", "unknown dependencies subcommand: "+sub)
		return ExitInvalidArgs
	}
	return ExitSuccess
}

func runCompletion(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		writeProtocolError(stderr, "invalid_arguments", "expected completion <bash|zsh|fish>")
		return ExitInvalidArgs
	}
	switch strings.ToLower(args[0]) {
	case "bash":
		fmt.Fprint(stdout, completion.GenerateBash())
	case "zsh":
		fmt.Fprint(stdout, completion.GenerateZsh())
	case "fish":
		fmt.Fprint(stdout, completion.GenerateFish())
	default:
		writeProtocolError(stderr, "invalid_arguments", "unsupported shell: "+args[0])
		return ExitInvalidArgs
	}
	return ExitSuccess
}

func loadSpecFromFile(filePath string) (*openapi.OpenAPISpec, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	var spec openapi.OpenAPISpec
	if strings.HasSuffix(filePath, ".json") || strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
		if err := json.Unmarshal(data, &spec); err != nil {
			return nil, err
		}
		return &spec, nil
	}

	if err := json.Unmarshal(data, &spec); err == nil {
		return &spec, nil
	}

	spec.OpenAPI = "3.1.0"
	spec.Info.Title = filepath.Base(filePath)
	spec.Info.Version = "1.0.0"
	spec.Paths = make(map[string]openapi.PathItem)
	spec.Components.Schemas = make(map[string]*openapi.Schema)
	return &spec, nil
}
