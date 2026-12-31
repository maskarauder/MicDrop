# MicDrop para Argentina · Español rioplatense

En [MicDrop 0.1.10](https://github.com/maskarauder/MicDrop/releases/tag/v0.1.10)
(disponibles desde v0.1.8) las guías de audio y micrófono están en español
rioplatense. Los botones siguen en inglés. Antes de publicar el texto en cada
tienda, verificá qué versión recibe la gente en Argentina.

## Cómo encontrar la guía en el celu

En **Connection setup**, abrí la guía que está debajo de **Scan pairing QR**.
Si el celu está en inglés, buscá **Listen on your phone · Languages**.
Tocá el selector de idioma y elegí **Español (Argentina)**. Vas a ver
**Escuchá tu compu en el celu**. La guía de **Microphone** también cambia.
Para volver al idioma del sistema, elegí **Usar el idioma del celu**.
Si tu versión todavía no trae las guías, seguí los pasos de abajo.

## Google Play

Usá una [ficha personalizada por país](https://support.google.com/googleplay/android-developer/answer/9867158?hl=es)
para **Argentina**. Si ya existe una ficha que incluye al país, revisá la
segmentación antes de editarla. No cambies la ficha principal de español
latinoamericano (`es-419`) ni una ficha que también se vea en otros países.
Si solo vas a actualizar las instrucciones, usá únicamente la descripción
completa y conservá el nombre y la descripción breve actuales.

| Campo | Texto para copiar |
| --- | --- |
| Nombre de la app | [MicDrop: audio de PC al celu](play/title.txt) |
| Descripción breve | [Escuchá tu compu en hasta 4 celulares](play/short_description.txt) |
| Descripción completa | [Cómo escuchar, compartir el audio y usar el micrófono](play/full_description.txt) |

## App Store

[Apple usa español de México para Argentina](https://developer.apple.com/help/app-store-connect/reference/app-information/app-store-localizations/).
Conservá la [ficha general](../es-MX.md). Para la campaña argentina, creá
una [página de producto personalizada](https://developer.apple.com/app-store/custom-product-pages/)
con el [texto promocional rioplatense](apple/promotional_text.txt) en
español de México. Usá la captura de la conexión activa y después la de
configuración con el micrófono apagado. Compartí el enlace de la página
personalizada en la campaña local una vez aprobada. Cualquiera que tenga ese
enlace puede abrirla. Evitá asignarle búsquedas generales en español.

## Guía rápida para escuchar la compu en el celu

1. En tu PC con Windows 11 x64, instalá la [aplicación de escritorio gratuita](https://maskarauder.com/micdrop/).
   En **Audio**, elegí la salida que estás usando. En **Connection**, elegí tu
   red local, guardá los cambios y hacé clic en **Start host**.
2. Conectá el celu al wifi de tu casa. Podés usar la compu por cable de red.
   Abrí MicDrop en [Android](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop&hl=es_419&gl=AR)
   o en [iPhone](https://apps.apple.com/ar/app/micdrop-audio/id6834570593).
   Dejá **Play desktop audio** activado y **Send microphone** apagado.
3. En la compu, abrí **Phones → Pair a phone**. En el celu, tocá
   **Scan pairing QR**, escaneá el código y tocá **Connect**. Compará los
   identificadores de la solicitud. Hacé clic en **Approve** en la compu
   solo si coinciden. Si no coinciden, elegí **Reject**.
4. Bajá el volumen del celu y abrí la [prueba de sonido](https://maskarauder.com/tools/stereo-test/)
   **en la compu**. Si no escuchás nada, fijate si el audio está saliendo
   por otro dispositivo o si aparece **Deafened by computer**.
5. Para sumar a otra persona, dejá el primer celu conectado y generá un QR
   nuevo. Cada uno regula su volumen. Usen auriculares porque puede haber
   diferencias de tiempo entre los celulares.

Si también querés hablar, necesitás un cable de audio virtual instalado por
separado. Con el host detenido, en **Audio** elegí **CABLE Input** como
destino del micrófono si usás VB-CABLE. Guardá y volvé a iniciar el host.
En la aplicación donde vas a hablar elegí **CABLE Output** como entrada.
En el celu, activá **Send microphone** y tocá **Reconnect**. Si se conectan
varios micrófonos, la compu recibe una sola mezcla.
