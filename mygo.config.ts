// The configuration of the app, which `mygo dev` and `mygo build` evaluate with
// Bun.
export default () => {
  const macosSigningIdentity = process.env.MACOS_SIGNING_IDENTITY?.trim() || "";
  const macosNotaryProfile = process.env.MACOS_NOTARY_PROFILE?.trim() || "";
  const macosNotaryKeychain = process.env.NOTARY_KEYCHAIN?.trim() || "";

  return {
    name: "Ringo",
    identifier: "io.github.lyjw131.ringo",
    slug: "ringo",
    version: "1.2.0-rc.1",
    out: "build",
    updates: {
      publicKey: "M8wZ5hMXEhU7I2fkgaMrEFDoV8TF+xHphCzV4HfH7Q0=",
      github: "LYJW131/ringo",
    },
    resources: ["LICENSE", "THIRD_PARTY_NOTICES.md", "licenses/LGPL-2.1.txt"],
    macos: {
      icon: "icon/AppIcon.icon",
      minimumSystemVersion: "13.0",
      ...(macosSigningIdentity ? { signingIdentity: macosSigningIdentity } : {}),
      ...(macosNotaryProfile
        ? {
            notarize: {
              keychainProfile: macosNotaryProfile,
              ...(macosNotaryKeychain ? { keychain: macosNotaryKeychain } : {}),
            },
          }
        : {}),
    },
    linux: {
      comment: "A native Apple Music player",
      categories: ["AudioVideo", "Audio", "Player"],
      webview: false,
    },
  };
};
