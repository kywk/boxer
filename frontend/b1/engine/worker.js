
// build.sh prepends the matching Go runtime. Only in-memory inputs cross this boundary.
self.onmessage = async ({ data }) => {
  try {
    const go = new Go()
    self.boxerRequest = JSON.stringify(data.request)
    const { instance } = await WebAssembly.instantiate(data.wasm, go.importObject)
    await go.run(instance)
    if (self.boxerError) {
      const calls = self.boxerCalls === undefined ? undefined : JSON.parse(self.boxerCalls)
      return self.postMessage({ error: self.boxerError, calls })
    }
    if (self.boxerResult === undefined) throw new Error('Go engine exited without a result')
    self.postMessage({ value: JSON.parse(self.boxerResult) })
  } catch (error) {
    self.postMessage({ error: String(error.message || error) })
  }
}
