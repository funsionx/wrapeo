export async function run({ items }) {
  const remaining = items.filter(({ done }) => !done).map(({ title }) => title);
  return { complete: items.length - remaining.length, total: items.length, remaining };
}
