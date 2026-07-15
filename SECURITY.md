# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in RCA Agent, please report it responsibly.

**Do not open a public GitHub issue for security vulnerabilities.**

Instead, please use [GitHub Security Advisories](https://github.com/farhaan-shamsee/rca-agent/security/advisories/new) to report the vulnerability privately.

You should receive a response within 48 hours. If the vulnerability is confirmed, a fix will be developed and released as soon as possible.

## Scope

This policy applies to the RCA Agent codebase. It does not cover the security of the LLM backends (Azure OpenAI, Ollama) or Kubernetes clusters that RCA Agent connects to.

## Best Practices

When deploying RCA Agent:

- Store API keys and tokens in Kubernetes Secrets, not in plaintext.
- Use least-privilege RBAC for the service account (see `manifests/rbac.yaml`).
- Run the container as a non-root user (the default Dockerfile configuration).
- Use `--argocd-insecure` only in development environments.
