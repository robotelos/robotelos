type RouteParamValue = string | string[] | undefined;

type RouteParams = Record<string, RouteParamValue>;

function encodeRouteParamValue(value: RouteParamValue) {
  if (Array.isArray(value)) {
    return value.map((segment) => encodeURIComponent(segment)).join('/');
  }

  return typeof value === 'string' ? encodeURIComponent(value) : undefined;
}

export function resolveRouteHref(href: string, params: RouteParams) {
  return Object.entries(params).reduce((resolvedHref, [key, value]) => {
    const encodedValue = encodeRouteParamValue(value);

    if (!encodedValue) {
      return resolvedHref;
    }

    return resolvedHref
      .replaceAll(`[${key}]`, encodedValue)
      .replaceAll(`[...${key}]`, encodedValue)
      .replaceAll(`[[...${key}]]`, encodedValue);
  }, href);
}
