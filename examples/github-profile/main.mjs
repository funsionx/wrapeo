export async function run(_input, ctx) {
  return ctx.request("getProfile", {});
}
