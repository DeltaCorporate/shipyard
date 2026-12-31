# Contributing

Open an issue before a large change, so that we agree on it first.

1. Create a branch from `main`
2. Add a test that fails without your change
3. Run the tests:
   ```bash
   (cd cli && go test ./...)
   (cd api && go test ./...)
   (cd tests && make e2e-up && make e2e)   # needs Docker and kubectl
   ```
4. Add a line to `CHANGELOG.md` if users will notice the change
5. Open a pull request

## License of your contribution

Shipyard is under the [MIT License with the Commons Clause](LICENSE). By opening a pull request, you confirm that:

- you wrote the contribution, or have the right to submit it
- it is under the same license as the project
- Houmame LAZAR may also publish it under another license, as part of Shipyard

You keep the copyright of your work.
