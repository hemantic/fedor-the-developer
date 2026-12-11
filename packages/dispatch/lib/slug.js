/**
 * @param {string} text
 * @returns {string}
 */
export function slugify(text) {
  const slug = String(text ?? '')
    .toLowerCase()
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)
    .replace(/-+$/g, '');

  return slug || 'task';
}

/**
 * @param {number|string} issue
 * @param {string} slug
 */
export function branchName(issue, slug) {
  return `${issue}-${slugify(slug)}`;
}
