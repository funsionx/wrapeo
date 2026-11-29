import { readFileSync, writeFileSync } from 'node:fs';
import { Buffer } from 'node:buffer';
import { performance } from 'node:perf_hooks';
import process from 'node:process';

const [, , inputPath, resultPath, limit] = process.argv;
const exit = process.exit.bind(process);
const stringify = JSON.stringify;
const byteLength = Buffer.byteLength;
const now = performance.now.bind(performance);
const timeOrigin = performance.timeOrigin;
let timing = null;

function failed(code, message) {
  return stringify({ status: 'failed', error: { code, message } });
}

async function execute() {
  if (process.versions.node.split('.')[0] !== '26') {
    return failed('runtime_version', 'procedure requires Node.js 26');
  }

  let value;
  let started;
  try {
    const input = JSON.parse(readFileSync(inputPath, 'utf8'));
    started = now();
    timing = { started_ms: timeOrigin + started, elapsed_ms: 0, succeeded: false };
    const { run } = await import('./main.mjs');
    if (typeof run !== 'function') {
      return failed('missing_entrypoint', 'main.mjs must export a run function');
    }
    value = await run(input);
    timing.succeeded = true;
  } catch {
    return failed('procedure_error', 'JavaScript procedure threw an error');
  } finally {
    if (timing !== null) timing.elapsed_ms = now() - started;
  }

  let json;
  try {
    json = stringify(value);
  } catch {
    return failed('invalid_output', 'result cannot be serialized as JSON');
  }
  if (json === undefined) {
    return failed('invalid_output', 'result must be a JSON value');
  }
  if (byteLength(json, 'utf8') > Number(limit)) {
    return failed('output_limit', 'serialized result exceeds the size limit');
  }
  return `{"status":"succeeded","output":${json}}`;
}

const result = await execute();
writeFileSync(resultPath, '{"result":' + result + ',"timing":' + stringify(timing) + '}');
exit(0);
