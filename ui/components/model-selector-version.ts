/**
 * What the model picker hands back when a model is chosen: its CURRENT VERSION
 * id, which is what an agent binds to. A model without a current version has
 * nothing to bind, so it yields null and is shown disabled. It used to fall
 * back to the model's own id, which then went into a version column and failed
 * on the foreign key (#1049).
 */
export function selectableVersionId(model: {
  current_version_id: string | null;
}): string | null {
  return model.current_version_id ?? null;
}
