# BadgARR plug-in for Silo

The Silo side of [BadgARR](../README.md): it signs in to Silo, pairs with your BadgARR website,
applies the profile you picked there (badge images, badge size, rating badges) and shows what
Silo's posters show now.

![The plug-in's page in Silo: both connections, the last sync, and a title's poster and web player previews](../docs/images/silo-plugin.jpg)

Install it in Silo from **Admin › Plugins › Repositories › Add repository**:

```
https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/repository.json
```

(each release updates it on the `main` branch; `https://github.com/LukeSkywalker68/BadgARR/releases/latest/download/repository.json` works too)

See [Connect Silo](../README.md#connect-silo) for the setup and [docs/connect.md](../docs/connect.md)
for how it talks to Silo and to the website. Its page is built from `web/src/plugin` into `ui/`.
