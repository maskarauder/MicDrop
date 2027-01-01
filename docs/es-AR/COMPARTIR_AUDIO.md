# Cómo escuchar el audio de la compu en dos, tres o cuatro celulares por wifi

[English](../SHARE_PC_AUDIO.md) · **Español (Argentina)**

¿Quieren ver una peli sin despertar a nadie? Si vos tenés un iPhone y la otra
persona tiene un Android, cada uno puede usar sus propios auriculares y elegir
el volumen en su celu. Con [MicDrop](https://maskarauder.com/micdrop/) pueden
escuchar la misma compu con Windows 11 en **hasta cuatro celulares a la vez**.

Antes de empezar, fijate si se sigue escuchando la compu en la habitación.
MicDrop no apaga los parlantes de la PC. Usen auriculares porque el sonido
puede llegar con distinta demora a cada celu. Mirá
[cómo bajar el volumen en la habitación](#cómo-hago-para-que-no-suenen-los-parlantes-de-la-compu).

## Qué necesitás

- Una PC con Windows 11 x64. Bajá la [aplicación de escritorio gratuita](https://github.com/maskarauder/MicDrop/releases/latest).
  Elegí el instalador de Windows o descomprimí el ZIP portátil completo.
- MicDrop en cada celu. Tenés la versión para [Android 12 o posterior en arm64](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop&hl=es_419&gl=AR)
  y la de [iPhone con iOS 17 o posterior](https://apps.apple.com/ar/app/micdrop-audio/id6834570593).
  En ambas tiendas la compra es por única vez, sin suscripción. También hay
  [versiones gratuitas para instalar por tu cuenta](../../README.md#download--quick-start).
  La aplicación sigue el idioma del sistema en español, inglés, alemán y
  japonés (en versiones anteriores como v0.1.10, la interfaz aparece en inglés).
- Los celus y la compu en la misma red de casa. La compu puede estar conectada
  por cable de red. Evitá el wifi de invitados si no permite que los equipos
  se comuniquen entre sí. Para escuchar no necesitás crear una cuenta, instalar
  un cable de audio virtual ni dar acceso al micrófono.

## ¿Tengo que comprar la app para cada celu?

Depende de la tienda y de la cuenta. Instalá MicDrop en cada celu y vinculalo
por separado. La app gratuita de la compu admite **hasta cuatro celus a la vez**.

- **¿Dos iPhone o dos Android?** Con la cuenta que usaste para comprar MicDrop,
  podés [volver a descargar la app en otro iPhone compatible](https://support.apple.com/es-lamr/102417)
  o [reinstalarla en otro Android compatible](https://support.google.com/googleplay/answer/113410?hl=es-419)
  sin volver a pagar.
- **¿Un iPhone y un Android?** Pueden escuchar juntos. Las compras del App Store
  y de Google Play son independientes. Comprar la app en una tienda no habilita
  la descarga en la otra.
- **¿En casa usan cuentas distintas?** Antes de volver a pagar, revisá las
  compras compartidas. En el iPhone, MicDrop admite
  [Compartir en familia con la opción Compartir compras activada](https://support.apple.com/es-lamr/108774).
  En Android, buscá el ícono de la
  [Biblioteca familiar](https://support.google.com/googleplay/answer/7007852?hl=es-419)
  en la ficha de Google Play. La disponibilidad varía según el país.

## Probá primero con un solo celu

1. Abrí MicDrop en la compu. En **Audio**, elegí la salida por la que estás
   escuchando. Dejá desactivado el destino del micrófono del celu.
2. En **Conexión**, elegí el adaptador y la dirección de tu red de casa.
   Guardá los cambios y hacé clic en **Iniciar host**. Cuando Windows te lo pida,
   permití el acceso en tu red privada de confianza.
3. En el celu, activá **Salida de audio → Reproducir audio del escritorio** y dejá desactivada
   la opción **Micrófono → Enviar micrófono**. En el iPhone, permití el acceso a la red local.
4. En la compu, abrí **Teléfonos → Emparejar teléfono**. En el celu, tocá
   **Configuración de conexión → Escanear QR de vinculación**, escaneá el código privado y tocá **Conectar**. Dejá MicDrop
   abierto. Compará los identificadores de la solicitud en las dos pantallas.
   Aprobala en la compu solo si coinciden. Si tu compu ya figura como vinculada,
   pero el celu sigue sin conectarse, tocá **Reconectar**.
5. Bajá el volumen del celu y abrí la [prueba de sonido estéreo](https://maskarauder.com/tools/stereo-test/)
   **en el navegador de la compu**. Probá el auricular izquierdo y el derecho.
   Si abrís la prueba en el celu, no vas a saber si está llegando el audio de la PC.

## Sumá otro celular sin desconectar el primero

Dejá el primer celu reproduciendo el audio. Repetí los pasos 3 a 5
para cada celu que falte vincular.
Cada uno necesita su propio QR y su propia aprobación. Mantené los códigos
y los enlaces de vinculación en privado.

Para comprobar que los podés manejar por separado, seleccioná el segundo
celu en la compu y hacé clic en **Ensordecer**. El primero tiene que seguir
sonando. Hacé clic en **Oír audio** y fijate si vuelve el audio al segundo. Si
son tres o cuatro, repetí el procedimiento con cada celu. La próxima vez,
tocá **Reconectar** en los que ya estén vinculados.

| Qué querés hacer | Cómo hacerlo |
| --- | --- |
| Subir o bajar el volumen de un solo celu | Ajustá el volumen multimedia en ese celu. |
| Cortar el sonido que llega a un celu | Seleccionalo en la compu y usá **Ensordecer**. |
| Silenciar la voz de una persona en la mezcla | En la compu, elegí su celu y usá **Silenciar**. Para dejar de enviar la voz desde el celu, desactivá **Enviar micrófono**. |
| Hacerle lugar a otra persona | Tocá **Detener** en un celu conectado. Va a quedar vinculado. |
| Sacarle el acceso a un equipo | En **Teléfonos**, verificá que sea el equipo correcto y elegí **Eliminar teléfono**. También se cierra la invitación que esté abierta. |

## ¿Cómo hago para que no suenen los parlantes de la compu?

Si los parlantes tienen una perilla de volumen, bajala sin silenciar Windows
ni el reproductor. Fijate si la peli se sigue escuchando en cada celu.
**Ensordecer** corta el audio de un celular, así que no te sirve para esto.

Si los parlantes están integrados y tenés otro par de auriculares USB,
conectalo a la **compu**. Dejá los que van a usar conectados a los celus.

1. Poné un video cortito a bajo volumen. En Windows 11, abrí **Configuración →
   Sistema → Sonido → Mezclador de volumen**. En **Aplicaciones**, anotá qué
   [salida](https://support.microsoft.com/es-es/windows/hardware/audio/fix-app-audio-not-working-while-system-sounds-work-in-windows)
   usa el reproductor y cambiala por los auriculares USB.
2. Si ya estás transmitiendo, hacé clic en **Detener host** en la compu.
   Se van a desconectar todos. Hacé clic en **Audio → Actualizar dispositivos** y
   esperá a que se actualice la lista. En **Fuente de audio del escritorio**, elegí
   esos mismos auriculares. Hacé clic en **Guardar ajustes** y después en
   **Iniciar host**. En cada celu vinculado, tocá **Reconectar**.
3. Probá con la peli y fijate si se escucha algo en la habitación. Los
   auriculares de la compu siguen sonando. Todos pueden escuchar otras apps
   que usen [esa misma salida](https://learn.microsoft.com/es-es/windows/win32/coreaudio/loopback-recording).
   Si el navegador usa otra salida, una prueba ahí no te dice si se va a
   escuchar la peli.

Antes de desenchufar los auriculares de la compu, poné la peli en pausa.
Windows podría volver a usar los parlantes. Cuando termines, volvé a elegir
la salida que usabas antes en el reproductor y en MicDrop.

## ¿Por qué se escucha en un solo celu?

- **Uno solo muestra Conectado.** Si el otro celu ya tiene guardada esta
  compu, probá primero con **Reconectar**. Si sigue sin conectarse,
  revisá [la red local](https://maskarauder.com/guides/micdrop-connection-troubleshooting/).
  La PC puede recordar 16 celulares, pero solo cuatro pueden transmitir a la vez.
- **Los dos muestran Conectado.** En el que no se escucha, fijate si aparece
  **Ensordecido por el equipo** (o **Ensordecido desde el equipo**). Revisá **Reproducir audio del escritorio**, la salida elegida y
  el volumen multimedia. La compu puede conservar los ajustes de **Silenciar** y
  **Ensordecer** aunque la reinicies. Si no se escucha en ninguno, revisá
  [la salida de audio de Windows](https://maskarauder.com/guides/micdrop-no-sound/).
- **El audio llega más tarde a uno de los dos.** Probá con auriculares con
  cable en ambos celus para descartar la demora de Bluetooth. Después,
  [compará las dos conexiones](https://maskarauder.com/guides/reduce-pc-to-phone-audio-latency/).

## ¿También podemos usar los dos micrófonos?

Sí. Si van a hablar o grabar, instalá un [cable de audio virtual](https://maskarauder.com/guides/vb-cable-setup-windows/)
por separado en la compu. Si usás VB-CABLE, con el host detenido elegí
**CABLE Input** como destino del micrófono en **Audio**. Guardá y reiniciá
el host. En la aplicación de chat o grabación, elegí **CABLE Output** como
micrófono. Dejá desactivado el monitoreo de la entrada para evitar acoples.

En cada celu que vayan a usar para hablar, tocá **Detener**, activá **Enviar micrófono**
y tocá **Reconectar**. Usen auriculares. La compu recibe **una sola mezcla**
de los micrófonos activos. Si alguien solo quiere escuchar, puede dejar el suyo
apagado.
