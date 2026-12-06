import { writeSync } from 'node:fs';
import { createInterface } from 'node:readline';
import { Buffer } from 'node:buffer';
import process from 'node:process';
import { isMap, isNumberObject, isSet } from 'node:util/types';

const valueLimit = 1024 * 1024;
const parse = JSON.parse;
const stringify = JSON.stringify;
const isFinite = Number.isFinite;
const byteLength = Buffer.byteLength;
const from = Buffer.from;
const exit = process.exit.bind(process);
const Response = globalThis.Response;
const Request = globalThis.Request;
const lines = createInterface({input: process.stdin, crlfDelay: Infinity})[Symbol.asyncIterator]();
const next = lines.next.bind(lines);
let pending = Promise.resolve();

async function receive() {
  const {done, value} = await next();
  if (done) throw new Error('Runner disconnected');
  if (byteLength(value, 'utf8') > valueLimit + 1024) {
    throw new Error('Runner message exceeds the size limit');
  }
  return parse(value);
}

function send(message) {
  const bytes = from(message + '\n');
  let offset = 0;
  while (offset < bytes.length) offset += writeSync(1, bytes, offset);
}

function request(fields, signal) {
  const message = stringify({type: 'request', ...fields});
  if (byteLength(message, 'utf8') > valueLimit) throw new Error('Request exceeds the size limit');

  // Serialize access to the channel so concurrent JavaScript calls get the right reply.
  const transaction = pending.then(async () => {
    signal?.throwIfAborted();
    send(message);
    const {response} = await receive();
    if (!response) throw new Error('Procedure request was rejected or unavailable');
    return response;
  });
  pending = transaction.catch(() => {});
  if (!signal) return transaction;
  return new Promise((resolve, reject) => {
    const abort = () => reject(signal.reason);
    if (signal.aborted) abort();
    else signal.addEventListener('abort', abort, {once: true});
    transaction.then(resolve, reject).finally(() => signal.removeEventListener('abort', abort));
  });
}

const ctx = Object.freeze({
  async request(operation, params = {}) {
    if (typeof operation !== 'string' || !params || typeof params !== 'object' || Array.isArray(params)) {
      throw new TypeError('Expected an operation name and a JSON object');
    }
    return (await request({operation, params})).body;
  },
});

globalThis.fetch = async function (resource, options) {
  const target = new Request(resource, options);
  if (target.method !== 'GET' || target.body ||
      [...target.headers.keys()].some(key => key !== 'accept' && key !== 'user-agent') ||
      (options && Object.keys(options).some(key => !['method', 'signal', 'redirect', 'headers'].includes(key))) ||
      !['error', 'follow'].includes(target.redirect)) {
    throw new TypeError('Only public JSON GET requests with standard negotiation headers are supported');
  }
  const {status, body} = await request(
    {url: target.url, method: 'GET', redirect: target.redirect}, target.signal
  );
  return new Response([204, 205, 304].includes(status) ? null : stringify(body), {
    status,
    headers: {'Content-Type': 'application/json'},
  });
};

// Stdout is reserved for IPC. The supervisor discards stderr.
process.stdout.write = process.stderr.write.bind(process.stderr);

function failure(code, message) {
  return stringify({status: 'failed', error: {code, message}});
}

function validateJSONValue(_key, value) {
  // The replacer sees values after toJSON, before they can be omitted or coerced.
  if (isNumberObject(value)) value = +value;
  const type = typeof value;
  if ((type === 'number' && !isFinite(value)) ||
      type === 'undefined' || type === 'function' || type === 'symbol' ||
      isMap(value) || isSet(value)) {
    throw new TypeError('Invalid JSON value');
  }
  return value;
}

async function execute() {
  if (process.versions.node.split('.')[0] !== '26') {
    return failure('runtime_version', 'procedure requires Node.js 26');
  }

  let value;
  try {
    const {input} = await receive();
    const {run} = await import('file:///package/main.mjs');
    if (typeof run !== 'function') {
      return failure('missing_entrypoint', 'main.mjs must export a run function');
    }
    value = await run(input, ctx);
  } catch {
    return failure('procedure_error', 'JavaScript procedure threw an error');
  }

  let json;
  try {
    json = stringify(value, validateJSONValue);
  } catch {
    return failure('invalid_output', 'result must be a serializable JSON value');
  }
  if (byteLength(json, 'utf8') > valueLimit) {
    return failure('output_limit', 'serialized result exceeds the size limit');
  }
  return '{"status":"succeeded","output":' + json + '}';
}

send('{"type":"result","result":' + await execute() + '}');
exit(0);
