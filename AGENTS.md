# Development

Track work in the TestY MCP Server project in Taskboard (TESTY). Each ticket documents its acceptance criteria and dependencies. Start a feature branch from main and reference the ticket in the commit or PR. Review the diff against the agreed behavior and project standards before integration.

Use TestY terminology consistently. A case belongs to a suite inside a project. A case describes a procedure. A test or result in a test plan represents an execution.

Use the official Go MCP SDK and keep stdout exclusively for MCP messages during stdio operation. Check tool behavior through a client session. For end-to-end verification run `task e2e`.
