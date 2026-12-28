# Subtitle selection (issue #16)

Objetivo: agregar selección de subtítulos con filtro por idioma preferido, configurable desde Ajustes.
Rama: feat/subtitle-selection. Entrega: ask-on-risk.
Test runner: `go test ./...` (foco por paquete), `go vet ./...`, `gofmt -l .`.

## Specs

- S1 (issue #16): "Add a `Subtítulos` setting in `Ajustes`, disabled by default." "When `Subtítulos` is enabled, let the user configure a list of preferred subtitle languages." "Use that language list when querying/listing subtitles, so only languages the user cares about are shown."
- S2 (issue #16): "Add a subtitle selection step/panel after audio selection in the stream selection flow."
- S3 (user): "Agrega una nueva opcion al panel de ajustes para que el usuario decida esto, que el subtitulo se baje a parte con formato srt o que se use ffmpeg para embeberlo en el video, claro, la opcion no puede mantenerse activa si ffmpeg no esta instalado, por defecto quiero q venga en descargarlo a parte pero si el usuario intenta activar la opcion de embeberlo con ffmpeg se le debe avisar q debe instalarlo y devuelves la opcion a descarga a parte"
- S4 (issue #16): "With `Subtítulos` disabled (default), behavior stays unchanged." "The selected subtitle choice is applied consistently with the download flow."
- S5 (issue #16): "With `Subtítulos` enabled and languages configured, the subtitle panel shows only matching subtitle tracks/languages."
- S6 (user): "Si, perfecto, descargar subtitulos autogenerados resolveria bastante, agrega el fallback para q tambien agregue a esa lista los autogenerados"

Criterios de aceptación: con subtítulos desactivado no cambia el flujo/args actual; con subtítulos activado se pueden configurar idiomas preferidos, elegir subtítulo después del audio, y descargarlo como `.srt` aparte (default) o embeberlo con ffmpeg cuando esté instalado; si ffmpeg falta y se intenta activar embeber, se avisa y vuelve a “descargar aparte”. La lista incluye subtítulos manuales y, como fallback, autogenerados.

## Tasks

| ID | Spec | Route | Estado | Commit/Evidencia |
|---|---|---|---|---|
| T1 | S1,S3,S4 | inline | done | settings/store/model subtitle fields + parsing; `go test ./internal/store ./internal/format` |
| T2 | S1,S3,S4 | inline | done | Ajustes: toggle subtítulos, idiomas, modo sidecar/embed con guard ffmpeg; `go test ./internal/ui -run TestSubtitleEmbedMode` |
| T3 | S2,S5,S4 | inline | done | editor subtitle side + picker after audio, filtrado por idiomas; `go test ./internal/ui -run TestSubtitlePickerOpensAfterAudioSelectionAndFiltersLangs` |
| T4 | S3,S4,S5 | inline | done | args yt-dlp sidecar/embed y sync config manager; `go test ./internal/ytdlp -run TestDownloadCommandIncludesSubtitle` |
| T5 | S6,S5,S4 | inline | done | parsea automatic_captions como fallback y agrega --write-auto-subs; `go test ./internal/format ./internal/ytdlp -count=1` |

## Log

- L1 (2026-12-26, user): "Bien, pongamonos a desarrollar entonces, la 18 es dependiente de la 17 asi q vamos con la 16, comenzemos con un odd para abordar esta feature"
- L2 (2026-12-26, user): "Agrega una nueva opcion al panel de ajustes para que el usuario decida esto, que el subtitulo se baje a parte con formato srt o que se use ffmpeg para embeberlo en el video, claro, la opcion no puede mantenerse activa si ffmpeg no esta instalado, por defecto quiero q venga en descargarlo a parte pero si el usuario intenta activar la opcion de embeberlo con ffmpeg se le debe avisar q debe instalarlo y devuelves la opcion a descarga a parte"
- L3 (2026-12-26, evidence): Explorer map (ses_d4cbc6314ffei7ksQlz7JI9VBw) confirmó: no hay campos/args de subtítulos hoy; settings/store/UI/editor/download paths identificados; muxer Go no embebe subs; DownloadCommand/NeutralDownloadCommand/StreamCommand centralizan args; `--no-embed-subs` está en neutralPostprocessors.
- L4 (2026-12-26, decision): Usuario eligió modo configurable en Ajustes: sidecar `.srt` por defecto; embeber con ffmpeg opcional; si no hay ffmpeg no se puede activar embed y se revierte a sidecar con aviso.
- L5 (2026-12-26, evidence): Implementación inline en rama `feat/subtitle-selection`. Verificación: `go vet ./...` y `go test ./... -count=1` OK (store/format/remux/ui/ytdlp).
- L6 (2026-12-26, user): "Si, perfecto, descargar subtitulos autogenerados resolveria bastante, agrega el fallback para q tambien agregue a esa lista los autogenerados"
- L7 (2026-12-26, evidence): Se agregaron automatic_captions como fallback en `SubtitleTracks` y `--write-auto-subs` en args. `go test ./internal/format ./internal/ytdlp -count=1` OK.
