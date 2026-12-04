# wire-pod

`wire-pod` is fully-featured server software for the Anki (now Digital Dream Labs) [Vector](https://web.archive.org/web/20190417120536if_/https://www.anki.com/en-us/vector) robot. It was created thanks to Digital Dream Labs' [open-sourced code](https://github.com/digital-dream-labs/chipper).

It allows voice commands to work with any Vector 1.0 or 2.0 for no fee, including regular production robots.

## Installation

The installation guide exists on the wiki: [Installation guide](https://github.com/kercre123/wire-pod/wiki/Installation)

## Wiki

Check out the [wiki](https://github.com/kercre123/wire-pod/wiki) for more information on what wire-pod is, a guide on how to install wire-pod, troubleshooting, how to develop for it, and for some generally helpful tips.

## Donate

If you want to :P

[![Buy Me A Coffee](https://www.buymeacoffee.com/assets/img/custom_images/orange_img.png)](https://buymeacoffee.com/kercre123)

## PR guidelines

- Test it with a robot yourself first, if you can.
- Don't fill the code with tests and comments. Try to be relatively minimally invasive.
- No big overhauls of anything, please. Feel free to make your own fork if you want a new UI or something!
- PR descriptions should be concise. Briefly describe the old behavior, briefly describe the new behavior.

## Credits

- [Digital Dream Labs](https://github.com/digital-dream-labs) for open sourcing chipper and creating escape pod (which made this possible)
- [bliteknight](https://github.com/bliteknight) for making wire-pod more accessible with his easy-to-use pre-setup Linux boxes
- [dietb](https://github.com/dietb) for rewriting chipper and giving tips
- [fforchino](https://github.com/fforchino) for adding many features such as localization and multilanguage, and for helping out
- [xanathon](https://github.com/xanathon) for the publicity and web interface help
- Anyone who has opened an issue and/or created a pull request for wire-pod

### Environment and Climate Change Canada weather

In the web setup, select **Environment and Climate Change Canada**; no API key is needed. Set the robot's weather location to a supported Canadian city, for example `Toronto, Ontario, Canada`. Current observations and available hourly forecasts come from the [MSC GeoMet City Page Weather collection](https://eccc-msc.github.io/open-data/msc-data/citypage-weather/), which is experimental and covers selected Canadian locations. Ambiguous cities, unavailable or stale observations, and unavailable forecast hours return the normal weather error instead of guessed values. Responses are cached for five minutes.

Data source: Environment and Climate Change Canada. See the [data licence](https://eccc-msc.github.io/open-data/licence/readme_en/). To run the opt-in live-service test, set `WIREPOD_ENV_CANADA_LIVE_TEST=1` when running the `ttr` package tests.
