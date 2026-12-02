import { describe, expect, it } from 'vitest';

import {
  canonicalizeAuthConfigForSubmit,
  getAuthConfigStringValue,
  mergeAuthConfigMetadataFallbacks,
  removeAuthConfigAliases,
} from './model-auth-config';

describe('model auth config form helpers', () => {
  it('reads legacy endpoint values as the Base URL', () => {
    expect(
      getAuthConfigStringValue(
        {
          endpoint: 'https://proxy.example/openai',
        },
        'baseURL',
      ),
    ).toBe('https://proxy.example/openai');
  });

  it('reads legacy gateway keys as the API key', () => {
    expect(
      getAuthConfigStringValue(
        {
          gatewayApiKey: 'secret-from-gateway',
        },
        'apiKey',
      ),
    ).toBe('secret-from-gateway');
  });

  it('adds canonical API key and Base URL values before submit', () => {
    expect(
      canonicalizeAuthConfigForSubmit({
        endpoint: 'https://proxy.example/openai',
        gatewayApiKey: 'secret-from-gateway',
      }),
    ).toMatchObject({
      apiKey: 'secret-from-gateway',
      baseURL: 'https://proxy.example/openai',
    });
  });

  it('removes aliases when editing a canonical field', () => {
    expect(
      removeAuthConfigAliases(
        {
          baseURL: 'https://new.example/v1',
          endpoint: 'https://old.example/openai',
          gatewayUrl: 'https://gateway.example/v1',
        },
        'baseURL',
      ),
    ).toEqual({});
  });

  it('merges non-secret metadata fallbacks without copying metadata API keys', () => {
    expect(
      mergeAuthConfigMetadataFallbacks(
        {},
        {
          apiKey: 'metadata-secret-should-not-be-copied',
          deploymentName: 'gpt-5.4',
          endpoint: 'https://metadata.example/openai',
        },
      ),
    ).toEqual({
      deploymentName: 'gpt-5.4',
      endpoint: 'https://metadata.example/openai',
    });
  });
});
