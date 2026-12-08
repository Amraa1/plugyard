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
      sidebar: ['quickstart', 'docker', 'ai-agents'],
      customCss: ['./src/styles/plugyard.css'],
    }),
  ],
});
