# Accessibility

Boxr aims to make container operations usable by people with different access needs and across a wide range of terminal and automation environments.

## Current interface and support goals

Boxr is primarily a command-line and HTTP API tool. Accessibility work therefore prioritises:

- Plain, structured text output that can be read by terminal screen readers and copied into support reports.
- Machine-readable JSON output for workflows that cannot reliably parse tables or coloured terminal output.
- Clear error messages that identify the failed operation and provide actionable next steps without exposing secrets.
- Keyboard-operable command workflows that do not require mouse interaction.
- Respect for terminal capabilities, including reduced or disabled colour and animation where those presentation features exist.
- Documentation examples that include command-line alternatives to interactive workflows.

## Supported environments

Boxr targets supported Go platforms and Linux container hosts, with runtime features depending on host kernel capabilities and permissions. Terminal accessibility also depends on the terminal emulator, shell and assistive technology in use. The project does not claim that every terminal, screen reader or API client combination has been formally audited.

## Known limitations

- Some terminal tables and progress indicators may not be announced optimally by every screen reader.
- Interactive terminal applications and pseudo-terminal workloads inherit limitations from the host terminal and application being run.
- Kernel-dependent features may be unavailable on a host even when the CLI can describe or configure them.
- Automated accessibility testing is not yet a complete substitute for testing with assistive technologies.

## Reporting an accessibility barrier

Open a GitHub issue using the feature request template and select an accessibility-related title. Include the interface, operating system, terminal emulator or assistive technology, the expected result and the observed barrier. Do not include private data or credentials. The project welcomes small reproducible examples and suggestions for non-interactive alternatives.
