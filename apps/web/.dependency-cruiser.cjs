/** @type {import('dependency-cruiser').IConfiguration} */
module.exports = {
  forbidden: [
    {
      name: 'no-circular',
      severity: 'error',
      from: {},
      to: { circular: true },
    },
    {
      name: 'functions-isolated-from-src',
      severity: 'error',
      from: { path: '^functions/' },
      to: { path: '^src/' },
    },
    {
      name: 'src-cannot-import-functions',
      severity: 'error',
      from: { path: '^src/' },
      to: { path: '^functions/' },
    },
    {
      name: 'shared-pure-utilities',
      severity: 'error',
      from: { path: '^src/shared/' },
      to: {
        path: '^src/(components|screens|App\\.tsx|main\\.tsx|api/(client|queries))',
      },
    },
    {
      name: 'components-independent-of-screens-and-api-client',
      severity: 'error',
      from: { path: '^src/components/' },
      to: { path: '^src/(screens|App\\.tsx|main\\.tsx|api/(client|queries))' },
    },
    {
      name: 'api-independent-of-ui',
      severity: 'error',
      from: { path: '^src/api/' },
      to: { path: '^src/(shared|components|screens|App\\.tsx|main\\.tsx)' },
    },
    {
      name: 'screens-cannot-import-app-root',
      severity: 'error',
      from: { path: '^src/screens/' },
      to: { path: '^src/(App\\.tsx|main\\.tsx)' },
    },
    {
      name: 'no-cross-screen-imports-except-legacy-baseline',
      severity: 'error',
      from: {
        path: '^src/screens/',
        pathNot: '^src/screens/(InterviewScreen|ImproveScreen)\\.tsx$',
      },
      to: { path: '^src/screens/.*\\.tsx?$' },
    },
  ],
  options: {
    doNotFollow: {
      path: 'node_modules',
    },
    tsConfig: {
      fileName: 'tsconfig.json',
    },
  },
};
