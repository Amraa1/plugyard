import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  site: 'https://amraa1.github.io',
  base: '/plugyard',
  trailingSlash: 'always',
  integrations: [
    starlight({
      title: 'Plugyard',
      description: 'Open-source EV charger simulator for OCPP backend testing.',
      logo: { src: '../logo.png' },
      favicon: '/favicon.png',
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/Amraa1/plugyard' }],
      editLink: { baseUrl: 'https://github.com/Amraa1/plugyard/edit/main/website/' },
      sidebar: [
        'quickstart',
        {
          label: 'Charger & sites',
          collapsed: true,
          items: [
            { label: 'OCPP 1.6J', slug: 'sites-and-chargers/ocpp-16' },
            { label: 'OCPP 2.0.1', slug: 'sites-and-chargers/ocpp-201' },
          ],
        },
        { label: 'OCPP feature comparison', slug: 'ocpp-features' },
        'docker',
        'ai-agents',
      ],
      customCss: ['./src/styles/plugyard.css'],
    }),
  ],
});
