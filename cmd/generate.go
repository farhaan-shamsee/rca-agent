package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/farhaan-shamsee/rca-agent/internal/gather"
	"github.com/farhaan-shamsee/rca-agent/internal/llm"
	"github.com/farhaan-shamsee/rca-agent/internal/publisher"
	"github.com/farhaan-shamsee/rca-agent/internal/rca"
)

var validSeverities = []string{"low", "medium", "high", "critical"}

var generateCmd = &cobra.Command{
	Use:   "generate",
	Short: "Generate an RCA document from a fix description",
	Long: `Generate a structured Root Cause Analysis document by sending
a fix description to an LLM (Ollama or Azure OpenAI). The output includes
Summary, Timeline, Root Cause, Fix Applied, and Prevention sections.`,
	RunE: runGenerate,
}

var (
	flagDescription    string
	flagCluster        string
	flagSeverity       string
	flagEndpoint       string
	flagModel          string
	flagSince          string
	flagNoContext      bool
	flagNamespace      string
	flagKubeconfig     string
	flagArgoCDServer   string
	flagArgoCDToken    string
	flagArgoCDApp      string
	flagBackend        string
	flagAzureKey       string
	flagAzureVersion   string
	flagOutput         string
	flagArgoCDInsecure bool
	flagPublish        bool
	flagRepo           string
	flagBranchPrefix   string
	flagDryRun         bool
)

func init() {
	generateCmd.Flags().StringVarP(&flagDescription, "description", "d", "", "short summary of the fix applied (required)")
	generateCmd.Flags().StringVarP(&flagCluster, "cluster", "c", "", "cluster name where the fix was applied")
	generateCmd.Flags().StringVarP(&flagSeverity, "severity", "s", "medium", "severity level: low, medium, high, critical")
	generateCmd.Flags().StringVar(&flagBackend, "backend", "ollama", "LLM backend: ollama or azure")
	generateCmd.Flags().StringVarP(&flagEndpoint, "endpoint", "e", "", "LLM API endpoint URL")
	generateCmd.Flags().StringVarP(&flagModel, "model", "m", "", "model or deployment name")
	generateCmd.Flags().StringVar(&flagAzureKey, "azure-key", "", "Azure OpenAI API key (default: $AZURE_OPENAI_API_KEY)")
	generateCmd.Flags().StringVar(&flagAzureVersion, "azure-api-version", "", "Azure OpenAI API version (default: 2024-12-01-preview)")

	generateCmd.Flags().StringVar(&flagSince, "since", "1h", "time window for context gathering (e.g., 30m, 2h, 24h)")
	generateCmd.Flags().BoolVar(&flagNoContext, "no-context", false, "skip automatic context gathering")
	generateCmd.Flags().StringVarP(&flagNamespace, "namespace", "n", "", "Kubernetes namespace filter for events (default: all namespaces)")
	generateCmd.Flags().StringVar(&flagKubeconfig, "kubeconfig", "", "path to kubeconfig file (default: ~/.kube/config or in-cluster)")
	generateCmd.Flags().StringVar(&flagArgoCDServer, "argocd-server", "", "ArgoCD server URL (e.g., https://argocd.example.com)")
	generateCmd.Flags().StringVar(&flagArgoCDToken, "argocd-token", "", "ArgoCD API token (default: $ARGOCD_AUTH_TOKEN)")
	generateCmd.Flags().StringVar(&flagArgoCDApp, "argocd-app", "", "ArgoCD application name filter (default: all apps)")
	generateCmd.Flags().BoolVar(&flagArgoCDInsecure, "argocd-insecure", false, "skip TLS verification for ArgoCD server")
	generateCmd.Flags().StringVarP(&flagOutput, "output", "o", "", "save RCA to file (e.g., rca/2026-04-22-fix.md)")
	generateCmd.Flags().BoolVar(&flagPublish, "publish", false, "create a git branch, commit, and push the RCA file")
	generateCmd.Flags().StringVar(&flagRepo, "repo", ".", "path to git repo for publishing")
	generateCmd.Flags().StringVar(&flagBranchPrefix, "branch-prefix", "rca/", "prefix for auto-created branch name")
	generateCmd.Flags().BoolVar(&flagDryRun, "dry-run", false, "print the assembled prompt without calling the LLM")

	_ = generateCmd.MarkFlagRequired("description")

	rootCmd.AddCommand(generateCmd)
}

func runGenerate(cmd *cobra.Command, _ []string) error {
	if !isValidSeverity(flagSeverity) {
		return fmt.Errorf("invalid severity %q: must be one of %v", flagSeverity, validSeverities)
	}

	since, err := time.ParseDuration(flagSince)
	if err != nil {
		return fmt.Errorf("invalid --since value %q: %w", flagSince, err)
	}

	ctx := cmd.Context()
	stderr := cmd.ErrOrStderr()

	var contextSections []rca.ContextSection
	if !flagNoContext {
		var gatherers []gather.Gatherer

		gatherers = append(gatherers, gather.NewK8sGatherer(flagKubeconfig, flagNamespace, since))
		gatherers = append(gatherers, gather.NewGitGatherer(".", since))

		if flagArgoCDServer != "" {
			token := flagArgoCDToken
			if token == "" {
				token = os.Getenv("ARGOCD_AUTH_TOKEN")
			}
			if token != "" {
				gatherers = append(gatherers, gather.NewArgoCDGatherer(flagArgoCDServer, token, flagArgoCDApp, since, flagArgoCDInsecure))
			} else {
				fmt.Fprintln(stderr, "Warning: --argocd-server set but no token provided (use --argocd-token or $ARGOCD_AUTH_TOKEN)")
			}
		}

		fmt.Fprintf(stderr, "Gathering context (since=%s)...\n", flagSince)
		results := gather.GatherAll(ctx, stderr, gatherers...)
		for _, r := range results {
			contextSections = append(contextSections, rca.ContextSection{
				Source: r.Source,
				Data:   r.Data,
			})
		}
	}

	input := rca.GenerateInput{
		Description: flagDescription,
		Cluster:     flagCluster,
		Severity:    flagSeverity,
		Date:        time.Now().Format("2006-01-02"),
		Context:     contextSections,
	}

	if flagDryRun {
		fmt.Fprintln(cmd.OutOrStdout(), rca.BuildPrompt(input))
		return nil
	}

	client, err := buildLLMClient()
	if err != nil {
		return err
	}
	gen := rca.NewGenerator(client)

	fmt.Fprintf(stderr, "Generating RCA (backend=%s, model=%s)...\n", flagBackend, flagModel)

	result, err := gen.Generate(ctx, input)
	if err != nil {
		return fmt.Errorf("rca generation failed: %w", err)
	}

	fmt.Fprintln(cmd.OutOrStdout(), result)

	if flagOutput != "" {
		if err := os.MkdirAll(filepath.Dir(flagOutput), 0755); err != nil {
			return fmt.Errorf("create output directory: %w", err)
		}
		if err := os.WriteFile(flagOutput, []byte(result+"\n"), 0644); err != nil {
			return fmt.Errorf("write output file: %w", err)
		}
		fmt.Fprintf(stderr, "RCA saved to %s\n", flagOutput)
	}

	if flagPublish {
		if flagOutput == "" {
			return fmt.Errorf("--publish requires --output to specify the file to commit")
		}
		pub := publisher.NewGitPublisher(flagRepo, flagBranchPrefix)
		fmt.Fprintf(stderr, "Publishing RCA to git...\n")
		branch, err := pub.Publish(ctx, flagOutput, flagDescription, "")
		if err != nil {
			return fmt.Errorf("publish failed: %w", err)
		}
		fmt.Fprintf(stderr, "RCA pushed to branch: %s\n", branch)
		fmt.Fprintf(stderr, "Create a merge request from this branch to complete the review.\n")
	}

	return nil
}

func buildLLMClient() (llm.Client, error) {
	return newLLMClient(flagBackend, flagEndpoint, flagModel, flagAzureKey, flagAzureVersion)
}

func newLLMClient(backend, endpoint, model, azureKey, azureVersion string) (llm.Client, error) {
	switch backend {
	case "ollama":
		if endpoint == "" {
			endpoint = "http://localhost:11434"
		}
		if model == "" {
			model = "llama3.1"
		}
		return llm.NewOllamaClient(endpoint, model), nil

	case "azure":
		if endpoint == "" {
			return nil, fmt.Errorf("--endpoint is required for azure backend")
		}
		if model == "" {
			return nil, fmt.Errorf("--model (deployment name) is required for azure backend")
		}
		if azureKey == "" {
			azureKey = os.Getenv("AZURE_OPENAI_API_KEY")
		}
		if azureKey == "" {
			return nil, fmt.Errorf("azure API key required: use --azure-key or $AZURE_OPENAI_API_KEY")
		}
		return llm.NewAzureClient(endpoint, azureKey, model, azureVersion), nil

	default:
		return nil, fmt.Errorf("unknown backend %q: must be ollama or azure", backend)
	}
}

func isValidSeverity(s string) bool {
	for _, v := range validSeverities {
		if s == v {
			return true
		}
	}
	return false
}
