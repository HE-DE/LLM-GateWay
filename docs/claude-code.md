# Claude Code

Claude Code can use the gateway through the Anthropic-compatible endpoints exposed by the Gateway service.

```bash
export ANTHROPIC_BASE_URL=http://localhost:10080/anthropic
export ANTHROPIC_AUTH_TOKEN=<virtual-key-issued-by-control-plane>
```

The gateway accepts the virtual key from Claude Code's `x-api-key` header and forwards requests to the configured DeepSeek provider with the provider's encrypted upstream key.

Supported endpoints:

- `POST /anthropic/v1/messages`
- `POST /anthropic/v1/messages/count_tokens`

`POST /v1/messages` and `POST /v1/messages/count_tokens` are also available when a client expects the base URL to include `/v1`.

Configure the requested model name as a platform model in the control plane and grant it to the virtual key. The gateway rewrites that platform model to the model's upstream name before forwarding to DeepSeek.
