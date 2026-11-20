import { defineConfig } from 'orval'

export default defineConfig({
  api: {
    input: '../backend/openapi.json',
    output: {
      target: './src/generated/api.ts',
      mode: 'single',
      client: 'react-query',
      httpClient: 'fetch',
      override: { fetch: { includeHttpResponseReturnType: false, forceSuccessResponse: true } },
    },
  },
})
