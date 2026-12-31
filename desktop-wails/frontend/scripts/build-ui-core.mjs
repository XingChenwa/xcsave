import {spawnSync} from 'node:child_process';
import {existsSync, mkdirSync, readFileSync, writeFileSync} from 'node:fs';
import {dirname, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const frontend = fileURLToPath(new URL('../', import.meta.url));
const core = resolve(frontend, '../ui-core');
const target = 'wasm32-unknown-unknown';
const build = spawnSync('cargo', [
    'build', '--release', '--locked', '--target', target, '--target-dir', 'target',
], {cwd: core, stdio: 'inherit'});
if (build.error) throw build.error;
if (build.status !== 0) process.exit(build.status ?? 1);

const wasm = readFileSync(resolve(core, 'target', target, 'release/xcsave_ui_core.wasm'));
const module = new WebAssembly.Module(wasm);
if (WebAssembly.Module.imports(module).length) throw new Error('The UI core cannot import host functions');
const destination = resolve(frontend, 'src/theme/ui-core.wasm');
mkdirSync(dirname(destination), {recursive: true});
if (!existsSync(destination) || !wasm.equals(readFileSync(destination))) {
    writeFileSync(destination, wasm);
}
console.log('xcsave UI core', wasm.byteLength, 'bytes');
