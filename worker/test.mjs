import { spawnSync } from 'node:child_process';
import assert from 'node:assert/strict';

const binary = process.argv[2];
let cases = 0;
function test(mode, program, body, code, output = '', bytes = Buffer.byteLength(program), extra = []) {
  const args = ['--protocol', '1', '--mode', mode, '--program-bytes', String(bytes), ...extra];
  const r = spawnSync(binary, args, {
    input: Buffer.concat([Buffer.from(program), Buffer.from(body)]),
    env: { SECRET: 'private' }, timeout: 2500, encoding: 'utf8'
  });
  ++cases;
  assert.deepEqual([r.signal, r.status, r.stderr, r.stdout], [null, code, '', output], 'case ' + cases);
}

test('check', '"台"', '', 0);
test('single', '"台"', 'null', 0, '"台"\n');
test('single', '.x', '{"x":false}', 0, 'false\n');
test('first', '1,error("private")', 'null', 0, '1\n');
test('array', '1,error("private")', 'null', 4);
test('single', '1,2', '0', 4);
for (const mode of ['single', 'first', 'array']) test(mode, 'empty', '0', mode === 'array' ? 0 : 4);
test('array', 'range(64)', '0', 0, Array.from({length:64}, (_, i) => i + '\n').join(''));
test('check', 'private(', '', 2);
test('check', 'env', '', 2);
test('check', '.', '0', 3);
test('check', '.', '', 3, '', 2);
test('check', '.', '', 3, '', 1, ['--raw']);
test('check', Buffer.from([255]), '', 3);
for (const body of ['{"private":', '1 2', 'NaN', '01', 'null true', '1{}', '', Buffer.from([34,255,34])])
  test('single', '.', body, 3);
test('check', '.'.padEnd(4097), '', 5);
test('single', '.', ' '.repeat(262144) + '1', 5);
test('single', '"x"*262144', '0', 5);
test('array', '"x"*262141', '0', 5);
console.log(cases + ' protocol cases passed');

// Hold stdin open to inspect limits before the filter blocks further reads.
import { spawn } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { once } from 'node:events';
const child = spawn(binary, ['--protocol', '1', '--mode', 'check', '--program-bytes', '1']);
const exited = once(child, 'exit');
let limits;
for (let i = 0; i < 50; ++i) {
  limits = readFileSync('/proc/' + child.pid + '/limits', 'utf8');
  if (/Max address space\s+134217728\s+134217728/.test(limits)) break;
  await new Promise(resolve => setTimeout(resolve, 5));
}
assert.match(limits, /Max address space\s+134217728\s+134217728/);
assert.match(limits, /Max cpu time\s+1\s+1/);
assert.match(limits, /Max core file size\s+0\s+0/);
assert.deepEqual(await exited, [null, 'SIGALRM']);
console.log('rlimits and stdin timeout passed');
