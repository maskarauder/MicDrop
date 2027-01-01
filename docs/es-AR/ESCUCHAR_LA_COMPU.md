# Cómo escuchar el audio de la compu en el celu cuando te alejás del escritorio

[English](../LISTEN_AWAY_FROM_DESK.md) · **Español (Argentina)**

¿Dejaste un video exportándose y querés ir a preparar unos mates? Si el editor
hace un sonido al terminar, [MicDrop](https://maskarauder.com/micdrop/) te deja
escucharlo en el celu. También podés seguir escuchando un tutorial con los
auriculares y la pantalla del celular bloqueada. Dejá la compu encendida, sin
que entre en suspensión, y el programa de escritorio en marcha.

**Si ya vinculaste el celu en casa**, activá **Reproducir audio del escritorio**, dejá
**Enviar micrófono** apagado y tocá **Reconectar**. Probá exportar un video corto
antes de irte a otra habitación. Si solo aparece un cartel o cambia la barra de
progreso, no hay sonido para transmitir. MicDrop no controla la exportación ni
te manda una notificación cuando termina.

## Cómo empezar en la red de tu casa

1. Bajá la [aplicación gratuita para Windows 11 x64](https://github.com/maskarauder/MicDrop/releases/latest)
   y MicDrop para [iPhone con iOS 17 o posterior](https://apps.apple.com/ar/app/micdrop-audio/id6834570593)
   o [Android 12 o posterior en arm64](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop&hl=es_419&gl=AR).
   En las tiendas pagás una sola vez. También hay [versiones gratuitas para instalar por tu cuenta](../../README.md#download--quick-start).
   Para escuchar no necesitás habilitar el micrófono ni instalar un cable de audio virtual.
2. Conectá el celu al wifi de casa. La compu puede estar en la misma red por
   cable. Reproducí algo en la PC. En **Audio → Fuente de audio del escritorio**, elegí la
   salida por la que lo escuchás. En **Conexión**, elegí el adaptador de tu
   red en **Adaptador LAN**. Hacé clic en **Guardar ajustes** y después en **Iniciar host**.
   Si Windows te pide permiso, consultá la [guía de configuración](../WINDOWS_DESKTOP.md#start-without-a-console).
3. En el celu, activá **Salida de audio → Reproducir audio del escritorio** y dejá desactivada
   la opción **Micrófono → Enviar micrófono**. En el iPhone, permití el acceso
   a la red local. En la compu, abrí **Teléfonos → Emparejar teléfono**. En el celu,
   tocá **Configuración de conexión → Escanear QR de vinculación**, escaneá el código privado y tocá **Conectar**.
   Hacé clic en **Aprobar** en la compu solo si los códigos de solicitud coinciden.
   Si se guardó la vinculación pero el celu quedó desconectado, tocá **Reconectar**.
4. Empezá con el volumen bajo en el celu. Abrí la [prueba de sonido estéreo](https://maskarauder.com/tools/stereo-test/)
   en el **navegador de la compu**. Después probá el programa que vas a usar con
   el celu bloqueado. Cuando termines, tocá **Detener**. La vinculación queda guardada.

Si [varias personas escuchan la misma compu](COMPARTIR_AUDIO.md), pueden oír
otros sonidos que salgan por ese dispositivo. MicDrop no apaga los parlantes.
Para [no molestar a los demás](COMPARTIR_AUDIO.md#cómo-hago-para-que-no-suenen-los-parlantes-de-la-compu),
bajá el volumen con la perilla de los parlantes o elegí unos auriculares
conectados a la compu como salida de la app. Probá con el tutorial o el aviso
de fin de exportación antes de irte.

## La prueba se escucha, pero el aviso no

**¿Usás Adobe Media Encoder?** En [Editar → Preferencias → General](https://helpx.adobe.com/ar/media-encoder/desktop/encoding-quick-start-and-basics/preferences.html),
activá **Reproducir sonido al finalizar la codificación**. Probá con un solo
video corto en la cola. Escuchá el aviso en la compu y después repetí la
prueba con el celu bloqueado. Si hay errores, [el aviso suena distinto](https://helpx.adobe.com/ar/media-encoder/desktop/encoding-and-exporting/encode-export-video-audio.html).
Si te llaman o se corta el wifi, te podés perder el aviso.
Revisá el estado del trabajo en la compu.

Fijate si el programa tiene activado el aviso sonoro. En el
[mezclador de volumen de Windows](https://support.microsoft.com/es-es/windows/hardware/audio/fix-app-audio-not-working-while-system-sounds-work-in-windows),
revisá el volumen y la salida del programa. El navegador puede usar los parlantes
y el editor, unos auriculares USB. Para cambiar la salida que captura MicDrop,
hacé clic en **Detener host**. Se van a desconectar todos. Hacé clic en
**Audio → Actualizar dispositivos** y esperá a que se actualice la lista. En
**Fuente de audio del escritorio**, elegí la salida que usa el programa. Hacé clic en
**Guardar ajustes** y después en **Iniciar host**. En cada celu vinculado,
tocá **Reconectar**.

Si el celu dice **Ensordecido por el equipo** (o **Ensordecido desde el equipo**), elegí ese celular en la compu y
hacé clic en **Oír audio** para volver a escuchar. Si no aparece ese aviso,
[revisá la salida de audio](https://maskarauder.com/guides/micdrop-no-sound/).
Si en Android el audio se corta al bloquear la pantalla, revisá
[los ajustes de batería](../BETA_TESTING.md#background-battery-and-permission-settings).

## ¿Puedo usarlo con una aplicación de escritorio remoto?

Usá tu app de escritorio remoto para ver la pantalla y manejar la compu.
Si ya escuchás lo que necesitás, quizás te alcance con esa app. Si querés
seguir escuchando por MicDrop después de cerrar la vista remota, hacé esta
prueba mientras estés cerca de la compu.

1. Reproducí un video en la compu y fijate si lo escuchás por MicDrop.
2. Si usás **Windows App** de Microsoft en el iPhone o en Android, mantené
   presionada la PC que guardaste. En la
   [configuración de esa PC](https://learn.microsoft.com/es-es/windows-app/device-audio-folder-redirection-teams),
   elegí **Editar → Redireccionamiento de dispositivos y audio → Sonido →
   Reproducir en equipo remoto**. El audio puede seguir saliendo por los
   parlantes de la compu.
3. Conectate a la PC y después desconectate sin cerrar la sesión de Windows.
   Probá el sonido en ambos momentos. Windows puede
   [cambiar la salida de audio durante la conexión remota](https://learn.microsoft.com/es-es/windows/win32/coreaudio/loopback-recording).
   Si se corta, fijate si el video usa la salida que elegiste en MicDrop.
   Si elegiste **Salida predeterminada de Windows**, tocá **Detener** y después
   **Reconectar** en MicDrop en el celu para usar la salida predeterminada actual.

El escritorio remoto y MicDrop se conectan por separado. Si vas a usar
MicDrop con datos móviles, seguí los pasos de abajo.

## ¿Y si estoy fuera de casa?

Para escuchar con datos móviles o desde otra red, configurá
[tu propio servidor de conexión](../REMOTE_ACCESS.md#self-hosted-service-setup)
y [vinculá el celu con una invitación remota](../REMOTE_ACCESS.md#connect-the-apps)
antes de salir. Si no se puede establecer una conexión directa o elegís usar siempre un
intermediario, necesitás un servidor TURN para retransmitir el audio. El
alojamiento y los datos pueden tener costo. Probalo desde la otra red mientras
todavía estés cerca de la compu. En el iPhone [faltan más pruebas de cambio de red](../REMOTE_ACCESS.md).
