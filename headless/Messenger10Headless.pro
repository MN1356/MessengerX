TEMPLATE = app
TARGET = Messenger10Headless
CONFIG += qt warn_on release
CONFIG -= cascades10
QT += network
QT -= gui

simulator {
    INCLUDEPATH += $$PWD/src $$PWD/../src $$PWD/../build/opus-qnx-x86/include
    OPUS_LIB = $$PWD/../build/opus-qnx-x86/lib/libopus.a
} else {
    INCLUDEPATH += $$PWD/src $$PWD/../src $$PWD/../build/opus-qnx/include
    OPUS_LIB = $$PWD/../build/opus-qnx/lib/libopus.a
}

LIBS += -lbbsystem -lbb -lbbplatform -lbbdata -lbbpim -lunifieddatasourcec $$OPUS_LIB -lasound -laudio_manager
QMAKE_LFLAGS += -Wl,-rpath-link,$${QNX_DIR}/$${QNX_CPUDIR}/usr/lib/qt4/lib
QMAKE_CXXFLAGS += -Wno-psabi

SOURCES += src/main.cpp src/headless_service.cpp ../src/call_audio.cpp ../src/hub_integration.cpp ../src/i18n.cpp
HEADERS += src/headless_service.h ../src/call_audio.h ../src/hub_integration.h ../src/i18n.h

DESTDIR = app
OBJECTS_DIR = obj
MOC_DIR = moc
