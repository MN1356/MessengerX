TEMPLATE = app
TARGET = Messenger10Headless
CONFIG += qt warn_on release
CONFIG -= cascades10
QT += network
QT -= gui

LIBS += -lbbsystem -lbb -lbbplatform -lbbdata -lbbpim -lunifieddatasourcec
QMAKE_LFLAGS += -Wl,-rpath-link,$${QNX_DIR}/$${QNX_CPUDIR}/usr/lib/qt4/lib
QMAKE_CXXFLAGS += -Wno-psabi

INCLUDEPATH += $$PWD/src $$PWD/../src

SOURCES += src/main.cpp src/headless_service.cpp ../src/hub_integration.cpp
HEADERS += src/headless_service.h ../src/hub_integration.h

DESTDIR = app
OBJECTS_DIR = obj
MOC_DIR = moc
