- Before you end your turn, run `npm ci` and `npx tsc --noEmit`. Run `node --test` on the test files that cover what
  you changed.
- Never run `node --test` with no path. The gate runs it whole once you end your turn, and a failure comes back to you.
- Node strips the types from each `.ts` file it runs, and imports each file by its `.ts` name. tsc checks code
  written so when `tsconfig.json` sets `erasableSyntaxOnly` and `allowImportingTsExtensions`. Add each one it lacks.
- Give each test a name no other test has. The gate names a failed test by its name alone, not its file or suite.
