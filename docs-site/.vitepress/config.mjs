import { defineConfig } from 'vitepress'
import { slugify } from '../pages.mjs'

const sidebar = (base, t) => [
  { text: t.users, items: [
    { text: t.configuration, link: `${base}configuration` },
    { text: t.bank, link: `${base}bank-and-payouts` },
  ] },
  { text: t.admins, items: [{ text: t.deploy, link: `${base}deploy` }] },
  { text: t.developers, items: [
    { text: t.overview, link: `${base}PROJECT_OVERVIEW` },
    { text: t.storefront, link: `${base}storefront-architecture` },
    { text: t.events, link: `${base}events` },
    { text: t.i18n, link: `${base}i18n` },
    { text: t.roadmap, link: `${base}intelligence-roadmap` },
  ] },
]

const editLink = text => ({
  text,
  pattern: ({ frontmatter }) => `https://github.com/adirkuhn/commerceos/edit/master/${frontmatter.editPath}`,
})

export default defineConfig({
  title: 'CommerceOS',
  // Served at https://<owner>.github.io/commerceos/.
  base: '/commerceos/',
  srcDir: 'pages',
  cleanUrls: true,
  // The pages are plain Markdown: a <name> in a text is text, not HTML.
  markdown: { html: false, anchor: { slugify } },
  themeConfig: {
    socialLinks: [{ icon: 'github', link: 'https://github.com/adirkuhn/commerceos' }],
    search: {
      provider: 'local',
      options: { locales: { 'pt-BR': { translations: {
        button: { buttonText: 'Buscar', buttonAriaLabel: 'Buscar' },
        modal: {
          noResultsText: 'Nenhum resultado para',
          resetButtonTitle: 'Limpar busca',
          displayDetails: 'Mostrar detalhes',
          backButtonTitle: 'Fechar busca',
          footer: { selectText: 'abrir', navigateText: 'navegar', closeText: 'fechar' },
        },
      } } } },
    },
  },
  locales: {
    root: {
      label: 'English',
      lang: 'en',
      description: 'CommerceOS documentation',
      themeConfig: {
        editLink: editLink('Edit this page'),
        sidebar: sidebar('/', {
          users: 'Using CommerceOS', configuration: 'Configuration', bank: 'Bank, payouts and balances',
          admins: 'Running a server', deploy: 'Deployment',
          developers: 'Development', overview: 'Project overview', storefront: 'Storefront architecture',
          events: 'Events', i18n: 'Translations', roadmap: 'Intelligence roadmap',
        }),
      },
    },
    'pt-BR': {
      label: 'Português (Brasil)',
      lang: 'pt-BR',
      description: 'Documentação do CommerceOS',
      themeConfig: {
        editLink: editLink('Editar esta página'),
        outline: { label: 'Nesta página' },
        docFooter: { prev: 'Página anterior', next: 'Próxima página' },
        langMenuLabel: 'Mudar idioma',
        returnToTopLabel: 'Voltar ao topo',
        sidebarMenuLabel: 'Menu',
        darkModeSwitchLabel: 'Aparência',
        lightModeSwitchTitle: 'Mudar para o tema claro',
        darkModeSwitchTitle: 'Mudar para o tema escuro',
        sidebar: sidebar('/pt-BR/', {
          users: 'Usar o CommerceOS', configuration: 'Configuração', bank: 'Banco, repasses e saldos',
          admins: 'Manter o servidor', deploy: 'Implantação',
          developers: 'Desenvolvimento', overview: 'Visão geral do projeto', storefront: 'Arquitetura da loja virtual',
          events: 'Eventos', i18n: 'Traduções', roadmap: 'Roteiro de inteligência',
        }),
      },
    },
  },
})
