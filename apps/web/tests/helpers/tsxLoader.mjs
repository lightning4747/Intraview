import fs from 'node:fs';
import { register } from 'node:module';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import ts from 'typescript';

const selfUrl = new URL(import.meta.url);
const isHooksThread = selfUrl.searchParams.get('hooks') === '1';

if (!isHooksThread) {
  register(new URL('./tsxLoader.mjs?hooks=1', import.meta.url));
}

const ASSET_EXTENSIONS = new Set([
  '.css',
  '.png',
  '.jpg',
  '.jpeg',
  '.gif',
  '.svg',
  '.webp',
  '.ico',
]);

const CANDIDATE_SUFFIXES = [
  '.tsx',
  '.ts',
  '.mts',
  '.mjs',
  '.js',
  '/index.tsx',
  '/index.ts',
  '/index.js',
];

export async function resolve(specifier, context, nextResolve) {
  if (specifier.startsWith('./') || specifier.startsWith('../')) {
    const ext = path.extname(specifier).toLowerCase();
    if (ASSET_EXTENSIONS.has(ext) && context.parentURL?.startsWith('file://')) {
      const parentDir = path.dirname(fileURLToPath(context.parentURL));
      const resolvedPath = path.resolve(parentDir, specifier);
      return {
        shortCircuit: true,
        url: pathToFileURL(resolvedPath).href,
      };
    }
  }

  try {
    return await nextResolve(specifier, context);
  } catch (err) {
    if (
      err?.code === 'ERR_MODULE_NOT_FOUND' &&
      (specifier.startsWith('./') || specifier.startsWith('../') || specifier.startsWith('/')) &&
      context.parentURL?.startsWith('file://')
    ) {
      const parentDir = path.dirname(fileURLToPath(context.parentURL));
      const basePath = specifier.startsWith('/') ? specifier : path.resolve(parentDir, specifier);
      for (const suffix of CANDIDATE_SUFFIXES) {
        const candidate = basePath + suffix;
        if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) {
          return {
            shortCircuit: true,
            url: pathToFileURL(candidate).href,
          };
        }
      }
    }
    throw err;
  }
}

export async function load(url, context, nextLoad) {
  if (url.startsWith('file://')) {
    const cleanUrl = url.split('?')[0];
    const filePath = fileURLToPath(cleanUrl);
    const ext = path.extname(filePath).toLowerCase();

    if (ASSET_EXTENSIONS.has(ext)) {
      const exported = ext === '.css' ? '' : path.basename(filePath);
      return {
        format: 'module',
        shortCircuit: true,
        source: `export default ${JSON.stringify(exported)};`,
      };
    }

    if (ext === '.json') {
      const raw = fs.readFileSync(filePath, 'utf8');
      return {
        format: 'module',
        shortCircuit: true,
        source: `export default ${raw};`,
      };
    }

    if (ext === '.ts' || ext === '.tsx') {
      const source = fs.readFileSync(filePath, 'utf8');
      const { outputText } = ts.transpileModule(source, {
        fileName: filePath,
        compilerOptions: {
          target: ts.ScriptTarget.ES2022,
          module: ts.ModuleKind.ESNext,
          moduleResolution: ts.ModuleResolutionKind.Bundler,
          jsx: ts.JsxEmit.ReactJSX,
          esModuleInterop: true,
          allowImportingTsExtensions: true,
          verbatimModuleSyntax: false,
        },
      });
      return {
        format: 'module',
        shortCircuit: true,
        source: outputText,
      };
    }
  }

  return nextLoad(url, context);
}
