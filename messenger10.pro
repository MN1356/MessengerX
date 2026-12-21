TEMPLATE = lib
TARGET = messenger10
CONFIG += qt warn_on release plugin
QT += declarative network
QT -= gui
simulator {
    INCLUDEPATH += $$PWD/build/opus-qnx-x86/include
    OPUS_LIB = $$PWD/build/opus-qnx-x86/lib/libopus.a
} else {
    INCLUDEPATH += $$PWD/build/opus-qnx/include
    OPUS_LIB = $$PWD/build/opus-qnx/lib/libopus.a
}
LIBS += -lbbcascades -lbbdata -lbbsystem -lbbmultimedia -lbbdevice -lbbplatform -lbbpim -lunifieddatasourcec -lbb -lbbutility -lbps $$OPUS_LIB -lasound -laudio_manager -lcamapi
QMAKE_LFLAGS += -Wl,-Bsymbolic -Wl,-rpath-link,$${QNX_DIR}/$${QNX_CPUDIR}/usr/lib/qt4/lib
QMAKE_CXXFLAGS += -Wno-psabi

SOURCES += src/main.cpp src/backend.cpp src/backend_calls.cpp src/backend_media.cpp src/call_audio.cpp src/call_video.cpp src/voice_recorder.cpp src/hub_integration.cpp src/memory_patch.cpp src/i18n.cpp src/gif_animator.cpp
HEADERS += src/backend.h src/call_audio.h src/call_video.h src/voice_recorder.h src/hub_integration.h src/memory_patch.h src/i18n.h src/gif_animator.h

DESTDIR = app
OBJECTS_DIR = obj
MOC_DIR = moc
