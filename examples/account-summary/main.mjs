export async function run(input, ctx) {
  return ctx.request("invoiceCount", { month: input.month });
}
