module.exports = {
  uiPort: process.env.PORT || 1880,
  // The package binds the loopback interface. Compose leaves this unset and
  // listens on every interface inside its network.
  uiHost: process.env.NODERED_UI_HOST || "0.0.0.0",
  // Served by the platform at the same path, so the editor is same-origin.
  httpAdminRoot: "/automation/ui",
  httpNodeRoot: "/automation/hooks",
  mqttReconnectTime: 15000,
  serialReconnectTime: 15000,
  debugMaxLength: 1000,
  functionGlobalContext: {
    cogitor: {
      accountSlug: process.env.ACCOUNT_SLUG || "default",
      rulesBus: "platform/v1",
    },
  },
  exportGlobalContextKeys: false,
  credentialSecret: process.env.NODERED_CREDENTIAL_SECRET || "cogitor-nodered-dev",
  logging: {
    console: {
      level: "info",
      metrics: false,
      audit: false,
    },
  },
  editorTheme: {
    page: {
      title: "Automation",
      css: process.env.NODERED_EDITOR_CSS || "/data/editor.css",
    },
    header: {
      title: " ",
      url: null,
    },
    // Cogitor opens the editor inside its own shell; skip the Node-RED 4 tour.
    tours: false,
  },
};
