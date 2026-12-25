import starlight from '@astrojs/starlight';
import { defineConfig } from 'astro/config';

// The Pages workflow passes the address it publishes to. Locally the site serves from /.
const site = process.env.SITE_URL || 'https://tradehall.hudsonvilledigital.com';
const base = process.env.BASE_PATH || '/';

const repo = 'https://github.com/Hudsonville-Digital-Foundry/Tradehall';

export default defineConfig({
    site,
    base,
    trailingSlash: 'always',
    integrations: [
        starlight({
            title: 'Tradehall',
            description:
                'An open source portal for service businesses: clients, invoicing, support, proposals, and projects, on your own server.',
            logo: { src: './src/assets/mark.svg', replacesTitle: false },
            favicon: '/favicon.svg',
            social: [{ icon: 'github', label: 'GitHub', href: repo }],
            customCss: ['@fontsource-variable/instrument-sans', './src/styles/docs.css'],
            sidebar: [
                {
                    label: 'Start here',
                    items: [
                        { label: 'Introduction', slug: 'docs' },
                        'docs/running-locally',
                        'docs/deploying',
                        'docs/sqlite',
                        'docs/updating',
                        'docs/backups-and-storage',
                        'docs/restore-drill',
                        'docs/demo',
                        'docs/license',
                        'docs/brand',
                    ],
                },
                {
                    label: 'Using Tradehall',
                    items: [
                        'docs/clients-and-contacts',
                        'docs/leads',
                        'docs/booking',
                        'docs/checkups',
                        'docs/support-tickets',
                        'docs/agreements',
                        'docs/invoices-and-payments',
                        'docs/projects-and-time',
                        'docs/integrations',
                        'docs/sending-email',
                        'docs/stripe',
                        'docs/email-to-ticket',
                        'docs/security-reports',
                        'docs/messages',
                        'docs/text-messages',
                        'docs/phone-calls',
                        'docs/proposals-and-contracts',
                        'docs/custom-fields',
                        'docs/intake-forms',
                        'docs/themes-and-shortcuts',
                        'docs/cloudflare',
                        'docs/domains',
                        'docs/websites',
                        'docs/microsoft-365',
                        'docs/google-workspace',
                        'docs/1password',
                        'docs/shopify',
                        'docs/assets',
                        'docs/back-office',
                        'docs/client-reports',
                        'docs/analytics-and-errors',
                        'docs/automations',
                        'docs/ai-and-mcp',
                        'docs/chat',
                        'docs/two-factor',
                        'docs/single-sign-on',
                        'docs/portal-views',
                        'docs/audit-log',
                        'docs/monitoring',
                        'docs/notifications',
                    ],
                },
                {
                    label: 'Developers',
                    items: ['docs/modules', 'docs/live-updates', 'docs/releasing', 'docs/changelog'],
                },
            ],
        }),
    ],
});
