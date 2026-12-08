cmake_minimum_required(VERSION 3.16)
include($ENV{IDF_PATH}/tools/cmake/project.cmake)

# Only compile components required by main + bsp (skips unused Wi-Fi/BT/HTTP/MQTT stacks
# for offline CodeLabs cases, cutting ~500 compile units on cold builds).
idf_build_set_property(MINIMAL_BUILD ON)

project(FoloToy-AI-Passport)
