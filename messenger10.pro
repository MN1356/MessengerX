TEMPLATE = lib
TARGET = messenger10
CONFIG += qt warn_on release plugin
QT += declarative network
QT -= gui
INCLUDEPATH += $$PWD/build/opus-qnx/include
LIBS += -lbbcascades -lbbdata -lbbsystem -lbbmultimedia -lbbdevice -lbbplatform -lbbpim -lunifieddatasourcec -lbb -lbbutility -lbps $$PWD/build/opus-qnx/lib/libopus.a -lasound -laudio_manager -lcamapi
QMAKE_LFLAGS += -Wl,-Bsymbolic -Wl,-rpath-link,$${QNX_DIR}/$${QNX_CPUDIR}/usr/lib/qt4/lib
QMAKE_CXXFLAGS += -Wno-psabi

SOURCES += src/main.cpp src/backend.cpp src/backend_calls.cpp src/backend_media.cpp src/call_audio.cpp src/call_video.cpp src/voice_recorder.cpp src/hub_integration.cpp src/memory_patch.cpp src/i18n.cpp
HEADERS += src/backend.h src/call_audio.h src/call_video.h src/voice_recorder.h src/hub_integration.h src/memory_patch.h src/i18n.h

DESTDIR = app
OBJECTS_DIR = obj
MOC_DIR = moc
