import {build} from 'esbuild';
import {existsSync, readFileSync, writeFileSync} from 'node:fs';
import {dirname} from 'node:path';

const result = await build({
  entryPoints: ['index.js'], bundle: true, minify: true, metafile: true, write: false,
});
const licenses = new Map();
for (const file of Object.keys(result.metafile.inputs)) {
  if (!file.startsWith('node_modules/')) continue;
  let dir = dirname(file);
  while (!existsSync(dir + '/LICENSE')) {
    if (dir === '.') throw Error('Missing license: ' + file);
    dir = dirname(dir);
  }
  const license = readFileSync(dir + '/LICENSE', 'utf8').trim();
  if (!licenses.has(license)) licenses.set(license, new Set());
  licenses.get(license).add(dir.slice('node_modules/'.length));
}
const notices = Array.from(licenses, ([license, packages]) =>
  [...packages].join(', ') + '\n' + license).join('\n\n');
writeFileSync('editor.min.js', '/*!\n' + notices + '\n*/\n' + result.outputFiles[0].text);
