# Contributing

Thank you for looking at the ALAN research. It has one maintainer, so issues are the best place to start.

Everyone taking part is expected to follow the [code of conduct](CODE_OF_CONDUCT.md).

## What helps most

The project values a precise counterexample over a passing demo. Useful contributions include:

- a schedule, crash cut or input that breaks a stated invariant;
- a gap between the [monograph](paper/alan-dissertation.md) and the code;
- a proof step, citation or assumption that does not hold;
- a reproduction of a qualification record that gives a different result.

Please open an issue with the commit, the commands you ran and what you observed.

## Pull requests

[AGENTS.md](AGENTS.md) holds the research rules for every change, by a person or an agent. In short:

- Say whether a claim is proved, model-checked, tested or conjectured, and do not promote one to another without evidence.
- A change to semantics also updates the monograph, keeping `paper/alan-dissertation.md` and `paper/alan-dissertation.tex` in step.
- Keep failing traces and counterexamples. Never weaken a test to get a green build.
- Archived evidence under `docs/foundational/` records specific commits and is not edited.

The [CI guide](docs/ci.md) and the README list the test commands. Use Go 1.27.5 with CGO enabled. The module path stays `github.com/JakeFAU/alan-research`; the README explains why.

## License

Contributions are accepted under the [Apache License 2.0](LICENSE), the same license as the project.
