export function stringifyLabels(
  labels: Record<string, string> | undefined,
): string {
  if (!labels) {
    return '';
  }

  return Object.entries(labels)
    .map(([key, value]) => `${key}=${value}`)
    .join('\n');
}

export function parseLabelsInput(input: string): Record<string, string> {
  const result: Record<string, string> = {};
  const lines = input
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);

  for (const line of lines) {
    const separatorIndex = line.indexOf('=');
    if (separatorIndex <= 0) {
      continue;
    }

    const key = line.slice(0, separatorIndex).trim();
    const value = line.slice(separatorIndex + 1).trim();
    if (!key) {
      continue;
    }

    result[key] = value;
  }

  return result;
}
