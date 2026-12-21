// Only the host loads fixed, same-origin assets. The worker receives bytes, never paths.
function execute(request: object): Promise<unknown> {
  return new Promise((resolve, reject) => {
    const base = new URL('./engine/', document.baseURI)
    const worker = new Worker(new URL('worker.js', base))
    const controller = new AbortController()
    const timer = setTimeout(() => fail(new Error('Boxer engine timeout')), 5000)

    function dispose() {
      clearTimeout(timer)
      controller.abort()
      worker.terminate()
    }

    function fail(error: unknown) {
      dispose()
      reject(error)
    }

    worker.onerror = event => fail(new Error(event.message || 'Worker failed'))
    worker.onmessageerror = () => fail(new Error('Invalid worker message'))
    worker.onmessage = ({ data }) => {
      if (data.error) return fail(Object.assign(new Error(data.error), { calls: data.calls }))
      dispose()
      resolve(data.value)
    }

    fetch(new URL('boxer.wasm', base), { signal: controller.signal, mode: 'same-origin' })
      .then(response => {
        if (!response.ok) throw new Error(`boxer.wasm HTTP ${response.status}`)
        return response.arrayBuffer()
      })
      .then(wasm => worker.postMessage({ request, wasm }, [wasm]))
      .catch(fail)
  })
}

/** A named case returns { status, headers, body }. An empty name checks all expectations and returns { passed }. */
export function simulate(flow: string, env: string, suite: string, caseName: string): Promise<unknown> {
  return execute({ op: 'simulate', flow, env, suite, caseName })
}

/** Returns the jq value directly, including null. Modes: single, first, array (up to 1024 results). */
export function runJQ(filter: string, input: Record<string, unknown>, mode: string): Promise<unknown> {
  return execute({ op: 'jq', filter, input, mode })
}
