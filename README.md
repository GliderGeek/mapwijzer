# Mapwijzer

Maakt een Excel-overzicht van alle bestanden in een verzameling archiefmappen.

- Je kiest een map. Je kiest zelf de indeling:
  - **Elke submap een eigen tabblad** (standaard). Bestanden die direct in de gekozen map staan, komen in een extra tabblad **Losse bestanden**.
  - **Alles in één tabblad**, genoemd naar de gekozen map. De kolom na de opdracht is dan de submap.
- Elk bestand in een archief (ook in submappen) wordt één rij:
  - **Kolom A**: een opdracht die het bestand opent. Plak die in Terminal (macOS) of PowerShell (Windows).
  - **Volgende kolommen**: het mappenpad, met de bestandsnaam in de laatste kolom.
- Bestanden en mappen die je wilt overslaan, worden weggelaten.
- Problemen komen in het tabblad **Waarschuwingen**: bestandsnamen die vaker voorkomen, mappen die niet gelezen konden worden, en tabbladnamen die ingekort moesten worden.

## Installeren en starten

Download de nieuwste versie van de [**Releases**-pagina](https://github.com/GliderGeek/mapwijzer/releases) van deze repository.

| | |
|---|---|
| **macOS** | Pak `Mapwijzer-mac.zip` uit en zet **Mapwijzer** in de map Apps. De eerste keer meldt macOS dat het programma niet geopend kan worden, omdat het niet ondertekend is door een bekende ontwikkelaar. Ga dan naar **Systeeminstellingen → Privacy en beveiliging**, scrol naar beneden en klik bij Mapwijzer op **Open toch**. Daarna start het gewoon met een dubbelklik. |
| **Windows** | Dubbelklik op `mapwijzer.exe`. Geeft SmartScreen een waarschuwing, klik dan op **Meer informatie → Toch uitvoeren**. |

## Gebruik

Mapwijzer opent in je standaardbrowser (Safari, Chrome, Edge, …). Alles blijft op je eigen computer: de pagina praat alleen met het Mapwijzer-programma dat op de achtergrond draait. De pagina heeft drie stappen:

1. **Kies de map**: klik op **Kies map…**, of plak het pad van de map in het tekstveld. Kies daaronder de indeling: elke submap een eigen tabblad, of alles in één tabblad. Je ziet direct welke tabbladen er komen.
2. **Wat moet worden overgeslagen?**: pas de lijst met patronen aan. Typ een nieuw patroon en klik op **Toevoegen** (meerdere tegelijk mag, gescheiden door komma's), klik op het × om er een te verwijderen, of klik op **Standaardlijst** om opnieuw te beginnen.
3. **Maak het overzicht**: kies eventueel een andere bestandsnaam en klik op **Maak Excel-overzicht**. Daarna kun je het bestand meteen openen, of tonen in Finder of Verkenner.

Het Excel-bestand wordt opgeslagen in de gekozen map (standaard als `mapstructuur.xlsx`). Mapwijzer onthoudt de laatst gekozen map, de patronen en de bestandsnaam voor de volgende keer.

**Stoppen**: sluit gewoon het tabblad; Mapwijzer stopt dan na een paar minuten vanzelf. Start je Mapwijzer terwijl het nog draait, dan opent de bestaande pagina opnieuw.

## Overslaan-patronen

Een patroon wordt vergeleken met de **naam van elk bestand en elke map**. Hoofd- en kleine letters maken niet uit. Komt een map overeen, dan wordt alles daarin ook overgeslagen.

| Patroon | Slaat over |
|---|---|
| `*Foto's*` | elk bestand of elke map met *Foto's* in de naam |
| `.*` | verborgen bestanden en mappen, zoals `.DS_Store` |
| `*.jpg` | alle .jpg-bestanden |
| `Thumbs.db` | precies die naam |
| `rapport_?.pdf` | `rapport_1.pdf`, `rapport_A.pdf`, … (`?` = één teken) |

De standaardlijst is `*Foto's*, .*, *.jpg, Thumbs.db, desktop.ini`.

## Bouwen (voor de beheerder)

Mapwijzer is pure Go (geen cgo), dus alles kan vanaf macOS of Linux gebouwd worden. Je hebt alleen Go nodig (en `zip`).

```
go run .        # direct proberen: opent de browser
go test ./...
./build.sh
```

`build.sh` maakt in `dist/`:
- `Mapwijzer.app` en `Mapwijzer-mac.zip` (universeel: Apple Silicon + Intel, met icoon, zonder Dock-icoon)
- `mapwijzer.exe` (Windows x64, zonder consolevenster; draait ook op Windows-laptops met een ARM-processor)

Het icoon staat in `icon.png`; de Mac-versie gebruikt `icon.icns`. Pas je `icon.png` aan, draai dan op een Mac `./make-icns.sh` en commit ook `icon.icns`. Een versienummer geef je mee met `VERSION=1.1.0 ./build.sh`.

### Release maken

Push een tag die met `v` begint:

```
git tag v1.1.0
git push origin v1.1.0
```

GitHub Actions ([release.yml](.github/workflows/release.yml)) test en bouwt dan op Linux en zet `Mapwijzer-mac.zip` en `mapwijzer.exe` in een nieuwe release. Het versienummer komt uit de tag. Bij elke push naar `main` en elke pull request draaien de tests op macOS, Windows en Linux ([ci.yml](.github/workflows/ci.yml)).

Instellingen worden bewaard in `Mapwijzer/settings.json` in de map met gebruikersinstellingen (macOS: `~/Library/Application Support`, Windows: `%AppData%`).

Om te testen kun je ook zonder browser draaien:

```
go run . --root "/pad/naar/archieven" --skip "*Foto's*,.*,*.jpg"
```

### Bestanden

| Bestand | Inhoud |
|---|---|
| `main.go` | start, opties, draaien zonder browser |
| `scan.go` | mappen doorlopen, overslaan, Excel schrijven |
| `webui.go` | lokale webserver en API voor de pagina |
| `web/index.html` | de pagina zelf |
| `opencmd.go` | de opdracht in kolom A per besturingssysteem |
| `platform_*.go` | mapvenster, bestand openen en tonen per besturingssysteem |
| `build.sh` | bouwt de Mac-app en de Windows-exe in `dist/` |
| `make-icns.sh` | maakt `icon.icns` uit `icon.png` (alleen macOS) |
| `.github/workflows/` | tests (CI) en releases |
