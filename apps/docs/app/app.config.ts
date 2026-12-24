export default defineAppConfig({
  header: { title: 'Halyard' },
  assistant: { floatingInput: false, explainWithAi: false },
  // The guides as tabs above every page but the home page; the sidebar
  // then lists only the open guide.
  navigation: { sub: 'header' },
  // Halyard's blue, as in the apps.
  ui: { colors: { primary: 'blue' } },
})
