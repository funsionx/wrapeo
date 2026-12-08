const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

export async function run({ release, scenario, step_ms: step }) {
  let retries = 0;
  let polls = 0;

  // Simulated API call. Each request and backoff takes real time, but no network is used.
  async function request(responses) {
    for (const response of responses) {
      await sleep(step);
      if (response.status < 400) return response.body;
      if (![429, 503].includes(response.status)) {
        throw new Error(`Release ${release}: API returned ${response.status}`);
      }
      if (response === responses.at(-1)) return null;
      retries++;
      await sleep(response.retryAfterMs ?? step);
    }
  }

  const changes = await request(scenario === 'broken'
    ? [{ status: 404 }]
    : [{ status: 429, retryAfterMs: step }, { status: 200, body: ['PR #42', 'PR #47'] }]);

  let ci;
  do {
    polls++;
    await sleep(step);
    ci = polls < 3 ? 'pending' : scenario === 'blocked' ? 'failed' : 'passed';
  } while (ci === 'pending');

  const linear = await request(scenario === 'partial'
    ? [{ status: 503 }, { status: 503 }, { status: 503 }]
    : [{ status: 200, body: { openBlockers: [] } }]);

  const findings = [`Changes: ${changes.join(', ')}`, `Required CI check: ${ci}`];
  if (!linear) findings.push('Linear unavailable after retries; blockers not checked.');
  else findings.push(`Open Linear blockers: ${linear.openBlockers.length}`);

  return {
    release,
    decision: ci === 'failed' || linear?.openBlockers.length ? 'blocked' : linear ? 'ready' : 'inconclusive',
    polls,
    retries,
    findings,
  };
}
