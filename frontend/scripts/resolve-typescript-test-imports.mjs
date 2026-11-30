// Node's type stripping does not resolve extensionless TypeScript imports.
// Keep the application's bundler imports unchanged and resolve them in tests.
export const resolve = async (specifier, context, nextResolve) => {
  try {
    return await nextResolve(specifier, context)
  } catch (error) {
    if (error.code !== "ERR_MODULE_NOT_FOUND" || !specifier.startsWith(".") ||
      !context.parentURL?.endsWith(".ts") || /\.[a-z]+$/i.test(specifier)) throw error
    return nextResolve(specifier + ".ts", context)
  }
}
