import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  site: 'https://amraa1.github.io',
  base: '/plugyard',
  trailingSlash: 'always',
  integrations: [
    starlight({
      title: 'Plugyard',
      description: 'Open-source OCPP charger simulator for testing a CSMS without hardware.',
      logo: { src: '../logo.png' },
      favicon: '/favicon.png',
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/Amraa1/plugyard' }],
      editLink: { baseUrl: 'https://github.com/Amraa1/plugyard/edit/main/website/' },
      sidebar: [
        {
          label: 'Get started',
          items: [
            { label: 'Download', slug: 'download' },
            { label: 'First charge in the browser', slug: 'web-ui' },
            { label: 'First charge on the command line', slug: 'quickstart' },
            { label: 'Docker', slug: 'docker' },
          ],
        },
        {
          label: 'Chargers and protocols',
          items: [
            { label: 'OCPP 1.6J', slug: 'sites-and-chargers/ocpp-16' },
            { label: 'OCPP 2.0.1', slug: 'sites-and-chargers/ocpp-201' },
            { label: 'Feature comparison', slug: 'ocpp-features' },
          ],
        },
        {
          label: 'Test guides',
          items: [
            { label: 'A charging transaction', slug: 'guides/charging-transaction' },
            { label: 'Many stations', slug: 'guides/multiple-stations' },
            { label: 'Offline recovery', slug: 'guides/offline-recovery' },
            { label: 'Smart charging', slug: 'guides/smart-charging' },
          ],
        },
        {
          label: 'Automation',
          items: [
            { label: 'Scenarios', slug: 'scenarios' },
            { label: 'HTTP API', slug: 'api' },
            { label: 'AI agents', slug: 'ai-agents' },
          ],
        },
        {
          label: 'Reference',
          items: [
            { label: 'CLI', slug: 'cli' },
            { label: 'Contributing', slug: 'contributing' },
            { label: 'Privacy', slug: 'privacy' },
          ],
        },
      ],
      components: { Footer: './src/components/Footer.astro' },
      routeMiddleware: './src/routeData.ts',
      customCss: ['./src/styles/plugyard.css'],
    }),
  ],
});
