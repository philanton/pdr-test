import assert from 'node:assert/strict';
import { readdir, readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
const root = new URL('../dist/', import.meta.url);
async function files(directory) {
  const entries = await readdir(directory, { withFileTypes: true });
  return (await Promise.all(entries.map(entry => entry.isDirectory() ? files(new URL(`${entry.name}/`, directory)) : new URL(entry.name, directory)))).flat();
}
const built = await files(root);
assert(built.some(path => path.pathname.endsWith('.js')), 'Build the frontend first');
const forbidden = ['development-exam-api', 'pdr_dev_guest', 'PDR_MOCK_', '/dev-images/', 'correctPosition', 'Умовна схема', 'Перед початком поїздки ви помітили', 'Що варто зробити перед початком руху з місця?', 'Широка схема перехрестя', 'pdr-exam-session-v2', 'reviewCode', 'pdr_dev_flow', 'openMailbox', 'Локальна тестова скринька'];
for (const file of built) {
  const text = await readFile(file, 'utf8');
  for (const marker of forbidden) assert(!text.includes(marker), `${marker} leaked into ${fileURLToPath(file)}`);
}
console.log(`PASS: ${built.length} production files contain no mock API, guest credential, synthetic question/diagram, or development control markers`);
