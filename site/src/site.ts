export const repo = 'https://github.com/Hudsonville-Digital-Foundry/Tradehall';

/** A path inside the site, under the base path the site is published at. */
export function url(path = '') {
    const base = import.meta.env.BASE_URL.replace(/\/$/, '');
    return `${base}/${path.replace(/^\//, '')}`;
}
